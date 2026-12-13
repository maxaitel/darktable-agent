#include "probe.inc"

// A visible selection is expressed in normalized rendered coordinates.
// Convert all corners in the preview pipe, then clip to the module's ROI.
static inline gboolean _region(dt_iop_module_t *self,JsonObject *args,dt_agent_probe_t *t,
                               int box[4],JsonBuilder *b,gchar **err)
{
  const gboolean selected=json_object_has_member(args,"box");
  float q[4]={0,0,1,1};
  if(selected)
  {
    JsonObject *o=_obj(args,"box");
    if(o)
    {
      const char *keys[]={"left","top","right","bottom"};
      if(!_check_keys(o,"left top right bottom",err)) return FALSE;
      for(int i=0;i<4;i++)
      {
        if(!_in_range(json_object_get_member(o,keys[i]),0,1)) goto bad;
        q[i]=json_object_get_double_member(o,keys[i]);
      }
    }
    else if(!_read_vector(_arr(args,"box"),q,4,0,1)) goto bad;
    if(q[0]>=q[2] || q[1]>=q[3]) goto bad;
  }
  t->module=self;
  t->stage=0;
  if(!dt_agent_preview(t,selected ? q : NULL,err)) return FALSE;
  if(t->dsc.channels!=4)
  {
    dt_free_align(t->pixels);
    *err=g_strdup("this action requires full color input");
    return FALSE;
  }
  for(int i=0;i<4;i++)
  {
    const int length=(i%2) ? t->roi.height:t->roi.width;
    box[i]=CLAMP((int)(length*q[i]),0,length-1);
  }
  if(box[2]<=box[0] || box[3]<=box[1])
  {
    dt_free_align(t->pixels);
    *err=g_strdup("region is smaller than two preview pixels or outside the input");
    return FALSE;
  }
  _key_int(b,"input_width",t->roi.width);
  _key_int(b,"input_height",t->roi.height);
  _key_vector(b,"input_box",q,4);
  return TRUE;
bad:
  *err=g_strdup("box needs [left,top,right,bottom] in visible fractions 0..1");
  return FALSE;
}
