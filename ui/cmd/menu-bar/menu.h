#include <stddef.h>
#include <stdint.h>

enum PanoraAction {
    PanoraOpen = 1,
    PanoraPrevious,
    PanoraPause,
    PanoraResume,
    PanoraNext,
    PanoraAbout,
    PanoraSave,
    PanoraExclude,
    PanoraStop
};

int panoraIsMenuBundle(void);
void panoraRunMenu(void);
void panoraUpdateMenu(char *text, int previous, int pause, int paused, int next, int stop,
                      uint64_t view, char *source, char *resolution, char *placeholder, void *data, size_t length,
                      int save, int exclude, char *instance, char *history, int64_t imageID, char *feedback);
void panoraQuitMenu(void);
