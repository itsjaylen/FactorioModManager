//go:build linux

package main

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>

static gboolean clear_toplevel_geometry_hints(gpointer data) {
	GList *list = gtk_window_list_toplevels();
	for (GList *l = list; l != NULL; l = l->next) {
		if (GTK_IS_WINDOW(l->data)) {
			GdkGeometry empty = {0};
			gtk_window_set_geometry_hints(GTK_WINDOW(l->data), NULL, &empty, (GdkWindowHints)0);
		}
	}
	g_list_free(list);
	return G_SOURCE_REMOVE;
}

static void clearGeometryHintsAsync(void) {
	g_idle_add(clear_toplevel_geometry_hints, NULL);
}
*/
import "C"

// clearWaylandGeometryHints clears Wails v2's automatic GDK_HINT_MAX_SIZE clamp on Linux
// so Wayland tiling compositors can tile and fullscreen the window edge-to-edge without gaps.
func clearWaylandGeometryHints() {
	C.clearGeometryHintsAsync()
}
