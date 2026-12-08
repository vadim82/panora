//go:build wails

package main

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>

static gboolean present_panora(gpointer data) {
	const char *token = data;
	GList *windows = gtk_window_list_toplevels();
	for (GList *item = windows; item != NULL; item = item->next) {
		GtkWindow *window = GTK_WINDOW(item->data);
		if (gtk_window_get_transient_for(window) != NULL ||
		    g_strcmp0(gtk_window_get_title(window), "Panora") != 0)
			continue;
		gtk_window_deiconify(window);
		if (*token != '\0')
			gtk_window_set_startup_id(window, token);
		gtk_window_present(window);
		break;
	}
	g_list_free(windows);
	return G_SOURCE_REMOVE;
}

// The D-Bus handler runs on a Go goroutine. Only GTK's main loop may
// enumerate, restore or present the Wails window.
static void queue_present(char *token) {
	g_idle_add_full(G_PRIORITY_DEFAULT, present_panora, token, free);
}
*/
import "C"

func presentDesktopWindow(token string) {
	C.queue_present(C.CString(token))
}
