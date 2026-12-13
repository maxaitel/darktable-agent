// Profile selection, module lookup, diagnostics, rendering and measurement
// must all see the same history. Restore on every return, including errors.
static gboolean _at_step(JsonObject *p, JsonBuilder *b, gchar **err, _agent_render_fn render)
{
  const int saved=_cur ? _cur->dev->history_end : 0;
  JsonNode *node=p ? json_object_get_member(p,"history_end") : NULL;
  int step=saved;
  if(node && _cur)
  {
    const int count=g_list_length(_cur->dev->history);
    if(!_in_range(node,0,count) || json_node_get_double(node)!=json_node_get_int(node))
    {
      *err=_ERRF(API_E_PARAMS,"history_end","history_end must be a whole number 0..%d",count);
      return FALSE;
    }
    step=json_node_get_int(node);
  }
  if(step!=saved)
  {
    dt_dev_pop_history_items_ext(_cur->dev,step);
    _cur->pipe_changed=TRUE;
    _pipe_sync(_cur);
  }
  const gboolean ok=render==_render_session || render==_sample_session
      ? _with_display(p,b,err,render) : render(p,b,err);
  if(step!=saved)
  {
    dt_dev_pop_history_items_ext(_cur->dev,saved);
    _cur->pipe_changed=TRUE;
    _pipe_sync(_cur);
  }
  return ok;
}

static gboolean _scope_step(JsonObject *p, JsonBuilder *b, gchar **err)
{
  return _at_step(p,b,err,_scope);
}

static gboolean _matte_step(JsonObject *p, JsonBuilder *b, gchar **err)
{
  return _at_step(p,b,err,_mask_render);
}
