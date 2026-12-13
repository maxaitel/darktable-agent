// Small, typed boundary to iop/liquify.c. Links and autosmoothing belong
// to the plugin. The server only handles units and JSON.
typedef struct dt_agent_warp_t
{
  int id, segment, node_type, mode;
  float falloff[2], xy[5][2]; // center, strength tip, radius tip, curve controls
} dt_agent_warp_t;

#ifdef DT_AGENT_LIQUIFY
G_MODULE_EXPORT int dt_agent_liquify(dt_iop_module_t *m, dt_agent_warp_t *records, int count)
{
  dt_iop_liquify_params_t *p = m->params;
  if(count < 0)
  {
    int n = 0;
    for(int i = 0; i < MAX_NODES; i++)
    {
      if(!p->nodes[i].header.type || p->nodes[i].header.prev != -1) continue;
      for(int j = i; j >= 0; j = p->nodes[j].header.next)
      {
        if(j >= MAX_NODES || n >= MAX_NODES) return -1;
        const dt_liquify_path_data_t *d = p->nodes + j;
        dt_agent_warp_t *w = records + n++;
        w->id = j;
        w->segment = d->header.type;
        w->node_type = d->header.node_type;
        w->mode = d->warp.type;
        w->falloff[0] = d->warp.control1;
        w->falloff[1] = d->warp.control2;
        const float complex pairs[] = { d->warp.point, d->warp.strength, d->warp.radius,
                                         d->node.ctrl1, d->node.ctrl2 };
        for(int k = 0; k < 5; k++)
        {
          w->xy[k][0] = crealf(pairs[k]);
          w->xy[k][1] = cimagf(pairs[k]);
        }
      }
    }
    return n;
  }
  if(count > MAX_NODES) return -1;
  dt_iop_liquify_params_t temp = { 0 };
  for(int i = 0; i < count; i++)
  {
    const dt_agent_warp_t *w = records + i;
    if(w->id < 0 || w->id >= count || temp.nodes[w->id].header.type) return -1;
    dt_liquify_path_data_t *d = temp.nodes + w->id;
    d->header.idx = w->id;
    d->header.type = w->segment;
    d->header.node_type = w->node_type;
    d->header.next = d->header.prev = -1;
    if(w->segment != DT_LIQUIFY_PATH_MOVE_TO_V1)
    {
      if(!i) return -1;
      d->header.prev = records[i-1].id;
      temp.nodes[d->header.prev].header.next = w->id;
    }
    d->warp.type = w->mode;
    d->warp.control1 = w->falloff[0];
    d->warp.control2 = w->falloff[1];
    float complex *pairs[] = { &d->warp.point, &d->warp.strength, &d->warp.radius,
                               &d->node.ctrl1, &d->node.ctrl2 };
    for(int k = 0; k < 5; k++)
      *pairs[k] = w->xy[k][0] + w->xy[k][1] * I;
    if(cabsf(d->warp.radius-d->warp.point) < 1) return -1;
    if(d->header.prev >= 0 && cabsf(d->warp.point-temp.nodes[d->header.prev].warp.point) < 0.001f)
      return -1;
  }
  smooth_paths_linsys(&temp);
  *p = temp;
  return count;
}
#endif
