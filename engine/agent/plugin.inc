// Private hook compiled inside selected image operations. This gives the
// headless API access to the same static algorithms as the controls.
#include <json-glib/json-glib.h>
#define _ERR(code,key,message) g_strdup(message)
#define _ERRF(code,key,...) g_strdup_printf(__VA_ARGS__)
#include "common.inc"
#ifdef __cplusplus
#define DT_AGENT_LINK extern "C"
#else
#define DT_AGENT_LINK
#endif
#define DT_AGENT_HOOK DT_AGENT_LINK G_MODULE_EXPORT gboolean dt_agent_operation( \
    dt_iop_module_t *self, const char *action, void *params, JsonObject *args, JsonBuilder *b, gchar **err, dt_dev_pixelpipe_t *pipe)
DT_AGENT_HOOK;
