-- vim.ui.select() with goda-fi (goda_fi#select()):
--
--   vim.ui.select = require('goda_fi.select').ui_select
local M = {}

--- Choose one of {items} in a session "select" of goda-fi.
--- @param items any[]
--- @param opts table|nil {prompt, format_item, kind}
--- @param on_choice fun(item: any|nil, idx: integer|nil)
function M.ui_select(items, opts, on_choice)
  opts = opts or {}
  local format = opts.format_item or tostring
  -- Vim gets the texts only: the items stay here, as they are.
  local texts = {}
  for i, item in ipairs(items) do
    texts[i] = format(item)
  end
  local o = vim.empty_dict()
  if opts.prompt then
    o.prompt = opts.prompt
  end
  vim.fn['goda_fi#select'](texts, o, function(_, idx)
    if idx > 0 then
      on_choice(items[idx], idx)
    else
      on_choice(nil, nil)
    end
  end)
end

return M
