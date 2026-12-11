" goda_fi#select(): choose one of a list of items in a session "select", as
" vim.ui.select() of Neovim (lua/goda_fi/select.lua makes one of it).
"
" The source "select" of the binary lists the texts of the items, and the
" action "choose" of its kind calls goda_fi#select#_choose(). The callback is
" called once: with the item chosen, or with none when the UI went away
" without one (the action quit, or its window closed).

" The call waiting for its item: {id, items, callback[, chosen]}, or {}.
let s:pending = {}
let s:id = 0

function! goda_fi#select#_start(items, opts, callback) abort
  " The callback of a call before is called first: with none.
  call s:finish(v:null, 0)

  let Format = get(a:opts, 'format_item', v:null)
  let texts = []
  for item in a:items
    let text = Format isnot v:null ? Format(item)
          \ : type(item) == v:t_string ? item : string(item)
    " An item is one line.
    call add(texts, substitute(text, '\n', ' ', 'g'))
  endfor

  let s:id += 1
  let s:pending = {'id': s:id, 'items': a:items, 'callback': a:callback}
  let options = {
        \ 'name': 'select',
        \ 'sources': [{'name': 'select', 'params': {'id': s:id, 'items': texts}}],
        \ 'sourceOptions': {'select': {'defaultAction': 'choose', 'columns': []}},
        \ 'actionOptions': {'choose': {'quit': v:false}},
        \ }
  if has_key(a:opts, 'prompt')
    let options.uiOptions = {'_': {'filterPrompt': a:opts.prompt}}
  endif
  call extend(options, get(a:opts, 'options', {}))
  if !goda_fi#start(options)
    call s:finish(v:null, 0)
  endif
endfunction

" The action "choose" (the binary waits for it): the session quits once the
" action is done, then the callback is called.
function! goda_fi#select#_choose(id, index) abort
  if get(s:pending, 'id', 0) != a:id
    return
  endif
  let s:pending.chosen = a:index
  call timer_start(0, {-> s:chosen(a:id)})
endfunction

function! s:chosen(id) abort
  if get(s:pending, 'id', 0) != a:id
    return
  endif
  call goda_fi#ui#do_action('quit', {}, 'select')
  let index = s:pending.chosen
  call s:finish(get(s:pending.items, index - 1, v:null), index)
endfunction

" The window of the session went away: none was chosen, unless it shows
" again (the UI opens it again). Only for the call ID that waited when it
" went away: the window of a call chosen goes away (the quit of s:chosen()),
" and the next call may start before the timer, its window not shown yet.
function! s:left(id) abort
  if get(s:pending, 'id', 0) == a:id && !has_key(s:pending, 'chosen')
        \ && !goda_fi#ui#visible('select')
    call s:finish(v:null, 0)
  endif
endfunction

function! s:on_leave() abort
  let id = get(s:pending, 'id', 0)
  call timer_start(0, {-> s:left(id)})
endfunction

function! s:finish(item, index) abort
  if empty(s:pending)
    return
  endif
  let Callback = s:pending.callback
  let s:pending = {}
  try
    call call(Callback, [a:item, a:index])
  catch
    call goda_fi#util#print_error(v:exception)
  endtry
endfunction

augroup goda_fi_select
  autocmd!
  autocmd BufWinLeave * if getbufvar(str2nr(expand('<abuf>')), 'goda_fi_name') ==# 'select'
        \ | call s:on_leave() | endif
augroup END
