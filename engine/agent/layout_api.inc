#pragma once
#include "develop/blend_gui_internal.h"

#define DT_AGENT_DEFAULT_LAYOUT "plugins/darkroom/masks/default_group_preset"

// The native cache owns these fields up to the next preset change.
typedef struct dt_agent_layout_t
{
  const char *name, *label, *description;
  const dt_masks_layout_node_t *nodes;
  const char *const *keys;
  int n;
} dt_agent_layout_t;

GArray *dt_agent_layouts(void);
gboolean dt_agent_save_layout(const char *name, dt_develop_t *dev, const dt_masks_form_t *group);
