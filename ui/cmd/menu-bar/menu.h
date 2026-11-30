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
    PanoraStop,
    PanoraMore,
    PanoraClose
};

int panoraIsMenuBundle(void);
void panoraRunMenu(void);
void panoraUpdateMenu(char *text, int previous, int pause, int paused, int next, int stop,
                      uint64_t view, char *title, char *source, char *resolution, char *placeholder,
                      char *acceptedHistory, int64_t cursor, int loading, int busy, void *data, size_t length,
                      void *previousData, size_t previousLength, void *nextData, size_t nextLength,
                      int save, int exclude, char *instance, char *history, int64_t imageID, char *feedback);
void panoraQuitMenu(void);
