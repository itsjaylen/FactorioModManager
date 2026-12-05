package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// JobState tracks the currently running background operation streamed to Web UI clients via SSE.
type JobState struct {
	Busy    bool   `json:"busy"`
	Label   string `json:"label"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Item    string `json:"item"`
	Message string `json:"message"`
	Level   string `json:"level"` // "info", "success", "warn", "error"
	Seq     int64  `json:"seq"`
}

func (s *Server) tryStartJob(label string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job.Busy {
		return false
	}
	s.job.Seq++
	s.job = JobState{
		Busy:  true,
		Label: label,
		Level: "info",
		Seq:   s.job.Seq,
	}
	s.broadcastLocked()
	return true
}

func (s *Server) updateJobProgress(done, total int, item string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.job.Busy {
		return
	}
	s.job.Seq++
	s.job.Done = done
	s.job.Total = total
	s.job.Item = item
	s.broadcastLocked()
}

func (s *Server) finishJob(level, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.job.Seq++
	s.job = JobState{
		Busy:    false,
		Message: msg,
		Level:   level,
		Seq:     s.job.Seq,
	}
	s.broadcastLocked()
}

func (s *Server) emitNotice(level, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job.Busy {
		return
	}
	s.job.Seq++
	s.job = JobState{
		Busy:    false,
		Message: msg,
		Level:   level,
		Seq:     s.job.Seq,
	}
	s.broadcastLocked()
}

func (s *Server) broadcastLocked() {
	snap := s.job
	listener := s.jobListener
	for ch := range s.subscribers {
		select {
		case ch <- snap:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- snap:
			default:
			}
		}
	}
	if listener != nil {
		go listener(snap)
	}
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan JobState, 16)
	s.mu.Lock()
	s.subscribers[ch] = struct{}{}
	initial := s.job
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.subscribers, ch)
		s.mu.Unlock()
	}()

	writeEvent := func(st JobState) error {
		b, _ := json.Marshal(st)
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	if err := writeEvent(initial); err != nil {
		return
	}

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case st := <-ch:
			if err := writeEvent(st); err != nil {
				return
			}
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
