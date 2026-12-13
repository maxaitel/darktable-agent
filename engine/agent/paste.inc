// Scoped to a synchronous copy/style request on this thread. Default
// policy is darktable's own matching, masking and instance behavior.
typedef struct
{
  int masks, instances, style_edit, restore;
  gboolean request;
  GArray *links;
  GHashTable *existing;
  int source;
} dt_agent_paste_t;
extern _Thread_local dt_agent_paste_t dt_agent_paste;
struct dt_develop_t;
void dt_agent_paste_begin(struct dt_develop_t *dest);
void dt_agent_paste_end(struct dt_develop_t *dest);
