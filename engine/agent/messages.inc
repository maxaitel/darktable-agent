// Native alerts that normally go to the bottom of the darkroom window.
// Capture only the synchronous call on the API thread. No cross-image state.
extern _Thread_local GPtrArray *dt_agent_messages;
static inline void dt_agent_message(const char *s)
{
  if(!dt_agent_messages || !s || !*s || dt_agent_messages->len>=32) return;
  for(guint i=0;i<dt_agent_messages->len;i++)
    if(!g_strcmp0(g_ptr_array_index(dt_agent_messages,i),s)) return;
  g_ptr_array_add(dt_agent_messages,g_utf8_make_valid(s,-1));
}
