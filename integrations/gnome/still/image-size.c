// Query the same oriented metadata Mutter uses, without requesting a frame.
#include <gio/gunixinputstream.h>
#include <glycin.h>
#include <stdio.h>

int main(void) {
    // Panora passes a validated, read-only image descriptor to the helper.
    g_autoptr(GInputStream) stream = g_unix_input_stream_new(3, TRUE);
    g_autoptr(GlyLoader) loader = gly_loader_new_for_stream(stream);
    g_autoptr(GlyImage) image = gly_loader_load(loader, NULL);
    if (image == NULL)
        return 1;

    printf("%u %u\n", gly_image_get_width(image), gly_image_get_height(image));
    return 0;
}
