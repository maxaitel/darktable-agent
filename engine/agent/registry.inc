// Load a new, privately staged ICC file in a running worker. Never
// replace an existing handle: pixelpipes borrow them for their lifetime.
gboolean dt_agent_register_profile(const char *filename, gboolean input);
gboolean dt_agent_register_profile(const char *filename, gboolean input)
{
  dt_colorspaces_t *cp = darktable.color_profiles;
  GList *files = load_profile_from_dir(input ? "in" : "out");
  gboolean ok = FALSE;
  for(GList *i=files; i; i=i->next)
  {
    dt_colorspaces_color_profile_t *p = i->data;
    if(!dt_colorspaces_is_profile_equal(p->filename,filename))
    {
      dt_colorspaces_cleanup_profile(p->profile);
      free(p);
      continue;
    }
    int in=-1,out=-1,category=-1,work=-1;
    for(GList *l=cp->profiles;l;l=l->next)
    {
      const dt_colorspaces_color_profile_t *old=l->data;
      in=MAX(in,old->in_pos);
      out=MAX(out,old->out_pos);
      category=MAX(category,old->category_pos);
      work=MAX(work,old->work_pos);
    }
    if(input) p->in_pos=in+1;
    else
    {
      p->out_pos=out+1;
      p->display=p->display2=TRUE;
      if(!dt_colorspaces_get_matrix_from_output_profile(p->profile,NULL,NULL,NULL,NULL,0)
         && !dt_colorspaces_get_matrix_from_input_profile(p->profile,NULL,NULL,NULL,NULL,0))
      {
        p->category_pos=category+1;
        p->work_pos=work+1;
      }
    }
    cp->profiles=g_list_append(cp->profiles,p);
    ok=TRUE;
  }
  g_list_free(files);
  return ok;
}
