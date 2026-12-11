" The end-to-end scenario: the ff UI and the sources in a real Vim or
" Neovim. Failures go to $GODA_FI_RESULT; it says "ok" at the end.

set nocompatible
set encoding=utf-8
set hidden
let s:errors = []
let s:result = $GODA_FI_RESULT

execute 'set runtimepath^=' . fnameescape($GODA_VIM_DIR)
execute 'set runtimepath^=' . fnameescape($GODA_FI_DIR)
execute 'set runtimepath^=' . fnameescape($GODA_FI_UI_FF_DIR)
execute 'set runtimepath^=' . fnameescape($GODA_FI_UI_FILER_DIR)
let g:goda_fi#binary = $GODA_FI_BINARY
execute 'cd' fnameescape($GODA_FI_TREE)

" (Not defined without syntax on Vim.)
highlight Statement ctermfg=3

let s:events = []
augroup test
  autocmd!
  autocmd User GodaFi:uiReady call add(s:events, 'ready')
  autocmd User GodaFi:uiQuit call add(s:events, 'quit')
augroup END

function! s:check(name, got, want) abort
  if a:got !=# a:want
    call add(s:errors, printf('%s: got %s, want %s', a:name, string(a:got), string(a:want)))
  endif
endfunction

" Wait (5 seconds at most) for cond() to be true.
function! s:wait(name, cond) abort
  for _ in range(500)
    if a:cond()
      return 1
    endif
    sleep 10m
  endfor
  call add(s:errors, 'timed out: ' . a:name)
  return 0
endfunction

function! s:buf(name) abort
  return bufnr('goda-fi-ff-' . a:name)
endfunction

" The highlights of the buffer of {name}: [[row, col, length, group]].
function! s:highlights(name) abort
  let bufnr = s:buf(a:name)
  if has('nvim')
    let ns = nvim_get_namespaces()['goda-fi-ff']
    return nvim_buf_get_extmarks(bufnr, ns, 0, -1, {'details': v:true})
          \ ->filter({_, m -> has_key(m[3], 'hl_group')})
          \ ->map({_, m -> [m[1] + 1, m[2] + 1, m[3].end_col - m[2], m[3].hl_group]})
          \ ->sort()
  endif
  let hls = []
  for row in range(1, len(getbufline(bufnr, 1, '$')))
    for p in prop_list(row, {'bufnr': bufnr})
      call add(hls, [row, p.col, p.length, prop_type_get(p.type).highlight])
    endfor
  endfor
  return sort(hls)
endfunction

function! s:lines(name) abort
  return s:buf(a:name) < 0 ? [] : getbufline(s:buf(a:name), 1, '$')
endfunction

function! s:shown(name) abort
  return bufwinid(s:buf(a:name)) > 0 ? v:true : v:false
endfunction

" The lines once they are these.
function! s:wait_lines(name, want) abort
  call s:wait(a:name . ' ' . string(a:want), {-> s:lines(a:name) ==# a:want})
  return s:lines(a:name)
endfunction

" The name of the buffer, relative, with "/" (MS-Windows).
function! s:rel(bufnr) abort
  return substitute(fnamemodify(bufname(a:bufnr), ':.'), '\\', '/', 'g')
endfunction

" A path with the separators of the system (the binary makes them so).
function! s:p(path) abort
  return has('win32') ? substitute(a:path, '/', '\\', 'g') : a:path
endfunction

" The lines of the filer, without the spaces at their end.
function! s:flines(name) abort
  let bufnr = bufnr('goda-fi-filer-' . a:name)
  return bufnr < 0 ? [] : map(getbufline(bufnr, 1, '$'), 'substitute(v:val, " *$", "", "")')
endfunction

function! s:start(options) abort
  call goda_fi#start(a:options)
endfunction

" The lines of the preview: a window, a float or a popup.
function! s:preview_lines() abort
  if has('nvim')
    for w in nvim_list_wins()
      if nvim_win_get_config(w).relative !=# '' || getwinvar(w, '&previewwindow')
        if bufname(winbufnr(w)) =~# '^goda-fi-preview'
          return getbufline(winbufnr(w), 1, '$')
        endif
      endif
    endfor
    return []
  endif
  for w in popup_list() + range(1, winnr('$'))->map('win_getid(v:val)')
    if bufname(winbufnr(w)) =~# '^goda-fi-preview'
      return getbufline(winbufnr(w), 1, '$')
    endif
  endfor
  return []
endfunction

" The filter of filterInputFunc: "@deep" ("@" taken off by the callback).
function! MyInput(prompt, text, completion) abort
  return '@deep'
endfunction

" As cmdline#input(): input() with the completion given, "" when it fails.
function! WrappedInput(prompt, text, completion) abort
  try
    return input(a:prompt, a:text, a:completion)
  catch
    let g:wrapped_error = v:exception
    return ''
  endtry
endfunction

function! MyCallback(input) abort
  return a:input[0] ==# '@' ? a:input[1:] : a:input
endfunction

let s:all = ['a.txt', 'b.go', 'msg.log', 'sub/c.txt', 'sub/deep/d.md']

" Actions of the configuration (e2e/testbin) that call Vim functions.
function! E2EGrep(name, path) abort
  " As ddu.vim's example: rg in the directory, in a session pushed.
  call goda_fi#start({'name': a:name, 'push': v:true,
        \ 'sources': [{'name': 'rg', 'params': {
        \   'paths': [a:path], 'input': 'words'}}]})
endfunction

function! E2EMark(name, params, words) abort
  let g:marked = [a:name, a:params, a:words]
  " Persist: the UI stays.
  return 4
endfunction

function! E2EHello(words) abort
  let g:ui_hello = a:words
endfunction

function! s:run() abort
  " filerec: gathered, in a window of its own, focused.
  call s:start({'name': 'rec', 'sources': ['filerec']})
  call s:check('filerec', s:wait_lines('rec', s:all), s:all)
  call s:check('focus', bufnr('%'), s:buf('rec'))
  call s:check('windows', winnr('$'), 2)
  call s:check('filetype', &filetype, 'goda-fi-ff')
  call s:check('statusline', &l:statusline =~# '^\[goda-fi-rec\]', 1)
  call s:check('ready', s:events, ['ready'])

  " Filtered, the cursor on the first item.
  call goda_fi#redraw('rec', {'input': 'sub'})
  call s:check('filter', s:wait_lines('rec', ['sub/c.txt', 'sub/deep/d.md']),
        \ ['sub/c.txt', 'sub/deep/d.md'])
  call s:check('filter cursor', line('.'), 1)
  call s:check('status input', &l:statusline =~# ' sub$', 1)

  " The cursor moves in Vim; the action is on the item under it.
  call goda_fi#ui#do_action('cursorNext')
  call s:check('cursorNext', line('.'), 2)
  call goda_fi#ui#do_action('cursorNext', {'loop': v:true})
  call s:check('cursorNext loop', line('.'), 1)
  call s:check('get_item', get(goda_fi#ui#get_item(), 'word', ''), 'sub/c.txt')
  call goda_fi#ui#do_action('itemAction')
  call s:check('opened', s:rel('%'), 'sub/c.txt')
  call s:check('closed', [winnr('$'), s:shown('rec')], [1, v:false])
  call s:check('quit event', s:events, ['ready', 'quit'])

  " Resumed: the same input and items.
  call s:start({'name': 'rec', 'resume': v:true})
  call s:wait('resume', {-> s:shown('rec')})
  call s:check('resume', s:lines('rec'), ['sub/c.txt', 'sub/deep/d.md'])
  call s:check('resume focus', bufnr('%'), s:buf('rec'))

  " Two selected: the quickfix list.
  call goda_fi#ui#do_action('toggleSelectItem')
  call goda_fi#ui#do_action('cursorNext')
  call goda_fi#ui#do_action('toggleSelectItem')
  " (The lines highlighted: "Statement", defined at the top.)
  call s:wait('selected highlights', {-> len(s:highlights('rec')) == 2})
  call s:check('selected highlights', s:highlights('rec'),
        \ [[1, 1, 9, 'Statement'], [2, 1, 13, 'Statement']])
  call goda_fi#ui#do_action('itemAction', {'name': 'quickfix'})
  call s:check('quickfix', map(getqflist(), 's:rel(v:val.bufnr)'),
        \ ['sub/c.txt', 'sub/deep/d.md'])
  cclose

  " Closed with :quit, and started again: gathered again.
  call s:start({'name': 'rec', 'sources': ['filerec']})
  call s:wait_lines('rec', s:all)
  quit
  call s:check('quit', s:shown('rec'), v:false)
  sleep 100m
  call s:check('stays closed', s:shown('rec'), v:false)
  call s:start({'name': 'rec', 'sources': ['filerec'], 'input': 'deep'})
  call s:check('started again', s:wait_lines('rec', ['sub/deep/d.md']), ['sub/deep/d.md'])
  call goda_fi#ui#do_action('quit')
  call s:check('quit action', s:shown('rec'), v:false)

  " file: the directory.
  call s:start({'name': 'file', 'sources': ['file']})
  call s:check('file', s:wait_lines('file', ['a.txt', 'b.go', 'msg.log', 'sub/']),
        \ ['a.txt', 'b.go', 'msg.log', 'sub/'])
  " The preview of the item under the cursor.
  call goda_fi#ui#do_action('preview')
  let pwin = filter(range(1, winnr('$')), 'getwinvar(v:val, "&previewwindow")')
  call s:check('preview', len(pwin) == 1 ? getbufline(winbufnr(pwin[0]), 1, '$') : [], ['a'])
  call s:check('preview focus', bufnr('%'), s:buf('file'))
  call goda_fi#ui#do_action('quit')
  call s:check('preview closed', winnr('$'), 1)

  " A tree: the directories expanded under them (displayTree).
  call s:start({'name': 'tree', 'sources': ['file'], 'uiParams': {'ff': {'displayTree': v:true}}})
  call s:check('tree', s:wait_lines('tree', ['  a.txt', '  b.go', '  msg.log', '+ sub/']),
        \ ['  a.txt', '  b.go', '  msg.log', '+ sub/'])
  call cursor(4, 1)
  call goda_fi#ui#do_action('expandItem', {'isInTree': v:true})
  let want = ['  a.txt', '  b.go', '  msg.log', '- sub/', '   c.txt', ' + deep/']
  call s:check('expandItem', s:wait_lines('tree', want), want)
  call s:check('isInTree', line('.'), 5)
  call s:check('tree item', [goda_fi#ui#get_item().__level, goda_fi#ui#get_item().treePath =~# 'sub[\/]c\.txt$'], [1, 1])
  call cursor(6, 1)
  call goda_fi#ui#do_action('expandItem', {'mode': 'toggle'})
  let want = ['  a.txt', '  b.go', '  msg.log', '- sub/', '   c.txt', ' - deep/', '    d.md']
  call s:check('expandItem deeper', s:wait_lines('tree', want), want)
  call cursor(7, 1)
  call goda_fi#ui#do_action('collapseItem')
  let want = ['  a.txt', '  b.go', '  msg.log', '- sub/', '   c.txt', ' + deep/']
  call s:check('collapseItem', s:wait_lines('tree', want), want)
  call s:check('collapseItem cursor', line('.'), 6)
  call cursor(5, 1)
  call goda_fi#ui#do_action('itemAction')
  call s:check('tree open', s:rel('%'), 'sub/c.txt')

  " The filer: the root, the column filename, sorted, narrow.
  call s:start({'name': 'fl', 'ui': 'filer',
        \ 'sources': [{'name': 'file', 'options': {'columns': ['filename']}}],
        \ 'uiParams': {'filer': {'sort': 'filename', 'sortTreesFirst': v:true}}})
  let want = ['+ sub/', '  a.txt', '  b.go', '  msg.log']
  call s:wait('filer', {-> s:flines('fl')[1:] ==# want})
  call s:check('filer', s:flines('fl')[1:], want)
  call s:check('filer root', s:flines('fl')[0] =~# '^file:.*tree$', 1)
  call s:check('filer buffer', [bufnr('%'), &filetype], [bufnr('goda-fi-filer-fl'), 'goda-fi-filer'])
  call cursor(2, 1)
  call goda_fi#ui#do_action('expandItem')
  let want = ['- sub/', ' + deep/', '   c.txt', '  a.txt', '  b.go', '  msg.log']
  call s:wait('filer expand', {-> s:flines('fl')[1:] ==# want})
  call s:check('filer expand', s:flines('fl')[1:], want)
  call cursor(3, 1)
  call goda_fi#ui#do_action('cursorTreeBottom')
  call s:check('cursorTreeBottom', line('.'), 4)
  call goda_fi#ui#do_action('cursorTreeTop')
  call s:check('cursorTreeTop', line('.'), 3)
  call cursor(2, 1)
  call goda_fi#ui#do_action('itemAction', {'name': 'narrow'})
  let want = ['+ deep/', '  c.txt']
  call s:wait('filer narrow', {-> s:flines('fl')[1:] ==# want})
  call s:check('filer narrow', s:flines('fl')[1:], want)
  call s:check('filer narrow root', s:flines('fl')[0] =~# '^file:.*tree[\\/]sub$', 1)
  call goda_fi#ui#do_action('itemAction', {'name': 'narrow', 'params': {'path': '..'}})
  call s:wait('filer parent', {-> s:flines('fl')[0] =~# 'tree$' && len(s:flines('fl')) > 3})
  call s:wait('filer parent cursor', {-> getline('.') =~# 'sub/'})
  call s:check('filer parent cursor', getline('.') =~# 'sub/', 1)
  " The root line is the root item.
  call cursor(1, 1)
  call s:check('filer root item', goda_fi#ui#get_item().__level, -1)
  call goda_fi#ui#do_action('quit')

  " The file operations of the filer, in a directory of their own: input()
  " gets what is typed ahead, confirm() (not for typeahead in every
  " editor) the answers given.
  " (The Vim script of the kind, embedded, is sourced: its items were
  " opened.)
  call s:check('kind script', has_key(get(g:, 'goda#vimscripts', {}), 'autoload/goda_fi/kind/file.vim'), 1)
  let g:confirm_answers = []
  function! goda_fi#kind#file#confirm(msg, ...) abort
    let n = empty(g:confirm_answers) ? 0 : remove(g:confirm_answers, 0)
    return a:0 ? n : n == 1
  endfunction
  let ops = tempname()
  call mkdir(ops . '/sub', 'p')
  call writefile(['a'], ops . '/a.txt')
  call s:start({'name': 'ops', 'ui': 'filer',
        \ 'sources': [{'name': 'file', 'options': {'path': ops}}],
        \ 'actionOptions': {'_': {'quit': v:false}},
        \ 'uiParams': {'filer': {'sort': 'filename', 'sortTreesFirst': v:true}}})
  call s:wait('ops', {-> s:flines('ops')[1:] ==# ['sub/', 'a.txt']})
  call cursor(3, 1)
  call feedkeys("new.txt,newdir/\<CR>", 't')
  call goda_fi#ui#do_action('itemAction', {'name': 'newFile'})
  call s:wait('newFile', {-> s:flines('ops')[1:] ==# ['newdir/', 'sub/', 'a.txt', 'new.txt']})
  call s:check('newFile', s:flines('ops')[1:], ['newdir/', 'sub/', 'a.txt', 'new.txt'])
  call s:check('newFile cursor', getline('.'), 'newdir/')
  call cursor(5, 1)
  call feedkeys("\<C-u>" . ops . "/sub/renamed.txt\<CR>", 't')
  call goda_fi#ui#do_action('itemAction', {'name': 'rename'})
  call s:wait('rename', {-> filereadable(ops . '/sub/renamed.txt')})
  call s:check('rename', [filereadable(ops . '/new.txt'), filereadable(ops . '/sub/renamed.txt')], [0, 1])
  call s:wait('rename lines', {-> s:flines('ops')[1:] ==# ['newdir/', 'sub/', 'a.txt']})
  " Copied and pasted where it is: "Underbar".
  call cursor(4, 1)
  call goda_fi#ui#do_action('itemAction', {'name': 'copy'})
  let g:confirm_answers = [3]
  call goda_fi#ui#do_action('itemAction', {'name': 'paste'})
  call s:wait('paste', {-> s:flines('ops')[1:] ==# ['newdir/', 'sub/', 'a.txt', 'a.txt_']})
  call s:check('paste', s:flines('ops')[1:], ['newdir/', 'sub/', 'a.txt', 'a.txt_'])
  let g:confirm_answers = [1]
  call goda_fi#ui#do_action('itemAction', {'name': 'undo'})
  call s:wait('undo', {-> s:flines('ops')[1:] ==# ['newdir/', 'sub/', 'a.txt']})
  call s:check('undo', s:flines('ops')[1:], ['newdir/', 'sub/', 'a.txt'])
  " Several renamed: a name asked for each (in the order they were
  " selected).
  call cursor(4, 1)
  call goda_fi#ui#do_action('toggleSelectItem')
  call cursor(3, 1)
  call goda_fi#ui#do_action('toggleSelectItem')
  call feedkeys("\<C-u>" . ops . "/b.txt\<CR>\<C-u>" . ops . "/sub2\<CR>", 't')
  call goda_fi#ui#do_action('itemAction', {'name': 'rename'})
  call s:wait('renamed', {-> s:flines('ops')[1:] ==# ['newdir/', 'sub2/', 'b.txt']})
  call s:check('renamed', [isdirectory(ops . '/sub2'), filereadable(ops . '/b.txt'),
        \ filereadable(ops . '/sub2/renamed.txt')], [1, 1, 1])
  call win_gotoid(bufwinid(bufnr('goda-fi-filer-ops')))
  call cursor(2, 1)
  let g:confirm_answers = [1]
  call goda_fi#ui#do_action('itemAction', {'name': 'delete'})
  call s:wait('delete', {-> s:flines('ops')[1:] ==# ['sub2/', 'b.txt']})
  call s:check('delete', [s:flines('ops')[1:], isdirectory(ops . '/newdir')], [['sub2/', 'b.txt'], 0])
  call s:check('confirm answers', g:confirm_answers, [])
  call goda_fi#ui#do_action('quit')
  call delete(ops, 'rf')
  execute 'source' fnameescape(g:goda#vimscripts['autoload/goda_fi/kind/file.vim'])

  " The filer of a configuration of ddu-ui-filer: limitPath, the path
  " variables, updateOptions, checkItems, isGrouped, chooseAction,
  " inputAction, autoResize of a vertical split.
  " (s:p(): on MS-Windows, the filer gives the path with backslashes, where
  " the tempname() of Neovim 0.13 has slashes.)
  let fx = s:p(tempname())
  call mkdir(fx . '/a/b/c', 'p')
  call writefile(['x'], fx . '/a/b/c/x.txt')
  call writefile(['y'], fx . '/y.txt')
  call s:start({'name': 'fx', 'ui': 'filer',
        \ 'sources': [{'name': 'file', 'options': {'path': fx, 'limitPath': fx,
        \   'columns': ['filename']}}],
        \ 'actionOptions': {'_': {'quit': v:false}},
        \ 'uiParams': {'filer': {'sort': 'filename', 'sortTreesFirst': v:true,
        \   'split': 'vertical', 'autoResize': v:true}}})
  call s:wait('fx', {-> s:flines('fx')[1:] ==# ['+ a/', '  y.txt']})
  call s:check('filer path', [b:goda_fi_ui_filer_path, t:goda_fi_ui_filer_path], [fx, fx])
  call s:check('autoResize vertical', winwidth(0),
        \ min([max(map(getline(1, '$'), 'strdisplaywidth(substitute(v:val, " *$", "", ""))')) + 1,
        \   &columns / 2]))
  " limitPath: not above it.
  call goda_fi#ui#do_action('itemAction', {'name': 'narrow', 'params': {'path': '..'}})
  " (The items are gathered again: they come back after a while.)
  sleep 200m
  call s:wait('limitPath', {-> s:flines('fx')[1:] ==# ['+ a/', '  y.txt']})
  call s:check('limitPath', [s:flines('fx')[1:], b:goda_fi_ui_filer_path], [['+ a/', '  y.txt'], fx])
  " isGrouped.
  call cursor(2, 1)
  call goda_fi#ui#do_action('expandItem', {'mode': 'toggle', 'isGrouped': v:true})
  call s:wait('isGrouped', {-> s:flines('fx')[1:] ==# ['- a/b/c/', '   x.txt', '  y.txt']})
  call s:check('isGrouped', s:flines('fx')[1:], ['- a/b/c/', '   x.txt', '  y.txt'])
  call goda_fi#ui#do_action('expandItem', {'mode': 'toggle', 'isGrouped': v:true})
  call s:wait('isGrouped collapse', {-> s:flines('fx')[1:] ==# ['+ a/', '  y.txt']})
  " updateOptions and goda_fi#get_current().
  call s:check('get_current', goda_fi#get_current().uiParams.filer.sort, 'filename')
  call goda_fi#ui#do_action('updateOptions', {'uiParams': {'filer': {'displayRoot': v:false}}})
  call goda_fi#ui#do_action('redraw')
  call s:wait('updateOptions', {-> s:flines('fx') ==# ['+ a/', '  y.txt']})
  call s:check('updateOptions', s:flines('fx'), ['+ a/', '  y.txt'])
  " checkItems, from another window.
  call writefile(['z'], fx . '/z.txt')
  wincmd p
  call goda_fi#ui#do_action('checkItems')
  call s:wait('checkItems', {-> s:flines('fx') ==# ['+ a/', '  y.txt', '  z.txt']})
  call s:check('checkItems', s:flines('fx'), ['+ a/', '  y.txt', '  z.txt'])
  call win_gotoid(bufwinid(bufnr('goda-fi-filer-fx')))
  " inputAction: the name typed.
  call cursor(2, 1)
  call setreg('"', '')
  call feedkeys("yank\<CR>", 't')
  call goda_fi#ui#do_action('inputAction')
  call s:wait('inputAction', {-> getreg('"') ==# s:p(fx . '/y.txt')})
  call s:check('inputAction', getreg('"'), s:p(fx . '/y.txt'))
  " chooseAction: a session of the actions, pushed; the one chosen runs on
  " the items, back in the filer.
  call setreg('"', '')
  call cursor(3, 1)
  call goda_fi#ui#do_action('chooseAction')
  call s:wait('chooseAction', {-> index(map(s:lines('fx'), 'matchstr(v:val, "^\\S\\+")'), 'yank') >= 0})
  call cursor(index(map(s:lines('fx'), 'matchstr(v:val, "^\\S\\+")'), 'yank') + 1, 1)
  call goda_fi#ui#do_action('itemAction')
  call s:wait('chosen', {-> getreg('"') ==# s:p(fx . '/z.txt')})
  call s:check('chosen', getreg('"'), s:p(fx . '/z.txt'))
  call s:wait('chosen back', {-> bufnr('%') == bufnr('goda-fi-filer-fx')})
  call s:check('chosen back', s:flines('fx'), ['+ a/', '  y.txt', '  z.txt'])
  " pathhistory: the paths narrow left.
  call cursor(1, 1)
  call goda_fi#ui#do_action('itemAction', {'name': 'narrow'})
  " (The path changes before the items come: the action needs the item
  " under the cursor.)
  call s:wait('narrow a', {-> b:goda_fi_ui_filer_path ==# s:p(fx . '/a')
        \ && match(s:flines('fx'), 'b/') >= 0})
  call goda_fi#ui#do_action('itemAction', {'name': 'narrow', 'params': {'path': '..'}})
  call s:wait('narrow back', {-> b:goda_fi_ui_filer_path ==# fx})
  call s:start({'name': 'ph', 'sources': ['pathhistory']})
  call s:check('pathhistory', s:wait_lines('ph', [s:p(fx . '/a'), fx]), [s:p(fx . '/a'), fx])
  call goda_fi#ui#do_action('quit')
  call win_gotoid(bufwinid(bufnr('goda-fi-filer-fx')))
  " The split changed: opened again.
  call goda_fi#ui#do_action('updateOptions', {'uiParams': {'filer': {'split': 'horizontal', 'autoResize': v:false}}})
  call goda_fi#ui#do_action('redraw', {'method': 'uiRedraw'})
  call s:wait('split', {-> winwidth(bufwinid(bufnr('goda-fi-filer-fx'))) == &columns})
  call s:check('split', winwidth(bufwinid(bufnr('goda-fi-filer-fx'))), &columns)
  call goda_fi#ui#do_action('quit', {}, 'fx')
  " chooseAction with an autocommand that asks the session something when
  " the window of the actions closes (the action closes it): no deadlock.
  augroup test-winenter
    autocmd!
    autocmd WinEnter * call goda_fi#ui#do_action('checkItems')
  augroup END
  call setreg('"', '')
  call s:start({'name': 'ca', 'sources': [{'name': 'file', 'options': {'path': fx}}]})
  call s:wait('ca', {-> index(s:lines('ca'), 'y.txt') >= 0})
  execute index(s:lines('ca'), 'y.txt') + 1
  call goda_fi#ui#do_action('chooseAction')
  call s:wait('ca chooser', {-> index(map(s:lines('ca'), 'matchstr(v:val, "^\\S\\+")'), 'yank') >= 0})
  call cursor(index(map(s:lines('ca'), 'matchstr(v:val, "^\\S\\+")'), 'yank') + 1, 1)
  call goda_fi#ui#do_action('itemAction')
  call s:wait('ca chosen', {-> getreg('"') ==# s:p(fx . '/y.txt')})
  call s:check('ca chosen', getreg('"'), s:p(fx . '/y.txt'))
  augroup test-winenter
    autocmd!
  augroup END
  call goda_fi#ui#do_action('quit', {}, 'ca')
  call delete(fx, 'rf')

  " buffer: the buffers opened.
  edit b.go
  call s:start({'name': 'buf', 'sources': ['buffer']})
  call s:wait('buffer', {-> len(s:lines('buf')) == 2})
  call s:check('buffer', map(s:lines('buf'), 'matchstr(v:val, "\\S\\+$")'),
        \ ['sub/c.txt', 'b.go'])
  call s:check('buffer marks', s:lines('buf')[0] =~# '^\d\+ # ', 1)
  call goda_fi#ui#do_action('itemAction')
  call s:check('buffer open', s:rel('%'), 'sub/c.txt')

  " filepoint: the file under the cursor, at its line and column.
  edit msg.log
  call cursor(2, 3)
  call s:start({'name': 'point', 'sources': ['filepoint']})
  call s:check('filepoint', s:wait_lines('point', ['sub/c.txt:2:3']), ['sub/c.txt:2:3'])
  call goda_fi#ui#do_action('itemAction')
  call s:check('filepoint open', [s:rel('%'), line('.'), col('.')],
        \ ['sub/c.txt', 2, 3])
  " A URL: an item of the kind url.
  enew!
  call setline(1, 'see https://example.com/a?b=1 here')
  call cursor(1, 12)
  call s:start({'name': 'point', 'sources': ['filepoint']})
  call s:check('filepoint url', s:wait_lines('point', ['https://example.com/a?b=1']),
        \ ['https://example.com/a?b=1'])
  call s:check('url kind', goda_fi#ui#get_item().kind, 'url')
  call goda_fi#ui#do_action('itemAction')
  call s:check('url yank', getreg('"'), "https://example.com/a?b=1\n")
  " yank keeps the UI (Persist).
  call s:wait('url persist', {-> bufnr('%') == s:buf('point')})
  call goda_fi#ui#do_action('quit')
  enew!

  " fileexternal: what a command lists.
  let cmd = has('win32') ? ['cmd', '/c', 'echo b.go'] : ['sh', '-c', 'echo b.go; echo a.txt']
  let want = has('win32') ? ['b.go'] : ['b.go', 'a.txt']
  call s:start({'name': 'ext', 'sources': [{'name': 'fileexternal', 'params': {'cmd': cmd}}]})
  call s:check('fileexternal', s:wait_lines('ext', want), want)
  call goda_fi#ui#do_action('quit')

  " The cursor stays on its item while items arrive before it.
  if !has('win32')
    call s:start({'name': 'slow', 'sources': [
          \ {'name': 'fileexternal', 'params': {'cmd': ['sh', '-c', 'sleep 0.5; echo b.go']}},
          \ 'file']})
    call s:wait_lines('slow', ['a.txt', 'b.go', 'msg.log', 'sub/'])
    call cursor(3, 1)
    call s:check('slow', s:wait_lines('slow', ['b.go', 'a.txt', 'b.go', 'msg.log', 'sub/']),
          \ ['b.go', 'a.txt', 'b.go', 'msg.log', 'sub/'])
    call s:check('cursor kept', getline('.'), 'msg.log')
    call goda_fi#ui#do_action('quit')
  endif

  " The filter typed in the command line.
  call s:start({'name': 'rec', 'sources': ['filerec']})
  call s:wait_lines('rec', s:all)
  call feedkeys(":call goda_fi#ui#do_action('openFilterWindow')\<CR>.md\<CR>", 'xt')
  call s:check('filter window', s:wait_lines('rec', ['sub/deep/d.md']), ['sub/deep/d.md'])
  call goda_fi#ui#do_action('quit')

  " push and pop: the same window.
  call s:start({'name': 'pp', 'sources': ['file']})
  call s:wait_lines('pp', ['a.txt', 'b.go', 'msg.log', 'sub/'])
  call s:start({'name': 'pp', 'sources': ['filerec'], 'push': v:true})
  call s:check('push', s:wait_lines('pp', s:all), s:all)
  call goda_fi#pop('pp')
  call s:check('pop', s:wait_lines('pp', ['a.txt', 'b.go', 'msg.log', 'sub/']),
        \ ['a.txt', 'b.go', 'msg.log', 'sub/'])
  call s:check('pop window', [winnr('$'), bufnr('%')], [2, s:buf('pp')])
  call goda_fi#ui#do_action('quit')

  " rg: the matches, opened at their line.
  if executable('rg')
    call s:start({'name': 'rg', 'sources': [{'name': 'rg', 'params': {'input': 'words'}}]})
    call s:check('rg', s:wait_lines('rg', ['sub/c.txt:2:5: two words']), ['sub/c.txt:2:5: two words'])
    call goda_fi#ui#do_action('itemAction')
    call s:check('rg open', [s:rel('%'), line('.'), col('.')], ['sub/c.txt', 2, 5])
    " Volatile: searched again as the input changes.
    call s:start({'name': 'rg', 'sources': ['rg'],
          \ 'sourceOptions': {'rg': {'volatile': v:true}}})
    call goda_fi#redraw('rg', {'input': 'three'})
    call s:check('rg volatile', s:wait_lines('rg', ['sub/c.txt:3:1: three']), ['sub/c.txt:3:1: three'])
    call goda_fi#ui#do_action('quit')
  endif

  " line: from the cursor line, then the lines before.
  edit sub/c.txt
  call cursor(2, 1)
  call s:start({'name': 'line', 'sources': ['line']})
  call s:check('line', s:wait_lines('line', ['2: two words', '3: three', '1: one']),
        \ ['2: two words', '3: three', '1: one'])
  call goda_fi#redraw('line', {'input': 'thr'})
  call s:wait_lines('line', ['3: three'])
  call goda_fi#ui#do_action('itemAction')
  call s:check('line open', [s:rel('%'), line('.')], ['sub/c.txt', 3])

  " register: appended where the session was started.
  enew!
  call setreg('a', 'hello', 'v')
  call s:start({'name': 'reg', 'sources': ['register'], 'input': 'hello'})
  call s:wait('register', {-> index(s:lines('reg'), 'a: hello') >= 0})
  execute index(s:lines('reg'), 'a: hello') + 1
  call goda_fi#ui#do_action('itemAction')
  call s:check('register append', getline(1), 'hello')
  " The registers: without the special keys of a macro, with the UTF-8
  " characters that have the byte 0x80 ("、" is E3 80 81).
  call setreg('q', "a\<Left>b、一。")
  call s:check('register', filter(goda_fi#source#register#_list(), {_, r -> r.name ==# 'q'})[0].contents,
        \ ['ab、一。'])
  normal! 0
  " uiOptions.defaultAction goes before that of the kind.
  call s:start({'name': 'reg', 'sources': ['register'], 'input': 'hello',
        \ 'uiOptions': {'ff': {'defaultAction': 'insert'}}})
  call s:wait('register 2', {-> s:shown('reg') && bufnr('%') == s:buf('reg')
        \ && index(s:lines('reg'), 'a: hello') >= 0})
  execute index(s:lines('reg'), 'a: hello') + 1
  call goda_fi#ui#do_action('itemAction')
  call s:check('ui defaultAction', getline(1), 'hellohello')
  enew!

  " An alias: its own params (ls), its own options.
  call s:start({'name': 'alias', 'sources': ['filels'],
        \ 'sourceOptions': {'filels': {'matchers': ['matcherhidden'],
        \   'sorters': ['sorteralpha'], 'converters': ['converterhldir']}}})
  if !has('win32')
    call s:check('alias', s:wait_lines('alias', ['a.txt', 'b.go', 'msg.log', 'sub/']),
          \ ['a.txt', 'b.go', 'msg.log', 'sub/'])
    call goda_fi#ui#do_action('itemAction', {'name': 'tabopen'})
    call s:check('action alias', [tabpagenr('$'), s:rel('%')], [2, 'a.txt'])
    tabclose
  endif
  call goda_fi#ui#do_action('quit', {}, 'alias')

  " fileold: v:oldfiles.
  let v:oldfiles = [fnamemodify('b.go', ':p'), '/no/such/file']
  call s:start({'name': 'old', 'sources': ['fileold']})
  call s:check('fileold', s:wait_lines('old', ['b.go']), ['b.go'])
  call goda_fi#ui#do_action('quit')
  " The short names of the sources: what they share left out.
  call s:start({'name': 'old', 'sources': ['fileold', 'file'],
        \ 'uiParams': {'ff': {'displaySourceName': 'short'}}})
  call s:check('short names', s:wait_lines('old', ['[fold] b.go', '[f] a.txt', '[f] b.go', '[f] msg.log', '[f] sub/']),
        \ ['[fold] b.go', '[f] a.txt', '[f] b.go', '[f] msg.log', '[f] sub/'])
  call goda_fi#ui#do_action('quit')

  " autoResize, and autoAction: the preview follows the cursor.
  call s:start({'name': 'auto', 'sources': ['file'], 'uiParams': {'ff': {
        \ 'autoResize': v:true, 'startAutoAction': v:true,
        \ 'autoAction': {'name': 'preview', 'delay': 0}}}})
  call s:wait_lines('auto', ['a.txt', 'b.go', 'msg.log', 'sub/'])
  call s:check('autoResize', winheight(0), 4)
  call s:wait('autoAction', {-> s:preview_lines() ==# ['a']})
  call s:check('autoAction', s:preview_lines(), ['a'])
  call goda_fi#ui#do_action('cursorNext')
  call s:wait('autoAction next', {-> s:preview_lines() ==# ['package b']})
  call s:check('autoAction next', s:preview_lines(), ['package b'])
  call goda_fi#ui#do_action('toggleAutoAction')
  call s:check('toggleAutoAction', s:preview_lines(), [])
  call goda_fi#ui#do_action('quit')

  " The preview floating (a float of Neovim, a popup of Vim).
  call s:start({'name': 'float', 'sources': ['file'],
        \ 'uiParams': {'ff': {'previewFloating': v:true, 'previewFloatingBorder': 'single'}}})
  call s:wait_lines('float', ['a.txt', 'b.go', 'msg.log', 'sub/'])
  call goda_fi#ui#do_action('preview')
  call s:check('preview floating', s:preview_lines(), ['a'])
  call goda_fi#ui#do_action('preview', {'toggle': v:true})
  call s:check('preview toggled', s:preview_lines(), [])
  call goda_fi#ui#do_action('quit')

  " imageExts (Neovim, with a vim.ui.img of the test that says what it is
  " asked): the image over the preview window, which goes with it, as
  " large as it is or smaller to fit in, not stretched (a cell of 10x20
  " pixels).
  if has('nvim')
    execute 'lua' join([
          \ '_G.goda_fi_img = {}',
          \ 'local n = 0',
          \ 'vim.ui.img = {',
          \ '  set = function(d, o)',
          \ '    if type(d) == "string" then n = n + 1; d = n end',
          \ '    table.insert(_G.goda_fi_img, {"set", d, o.row, o.col,',
          \ '      o.width or vim.NIL, o.height or vim.NIL})',
          \ '    return d',
          \ '  end,',
          \ '  get = function() end,',
          \ '  del = function(id) table.insert(_G.goda_fi_img, {"del", id}); return true end,',
          \ '}'], "\n")
    let Img = {-> [luaeval('_G.goda_fi_img'), luaeval('(function() _G.goda_fi_img = {} end)()')][0]}
    call goda_fi#ui#ff#_cell_pixels(10, 20)
    " PNG of 2000x500 and of 100x60 pixels (what their headers say), and
    " one that is not.
    let images = tempname()
    call mkdir(images)
    let Be32 = {n -> list2blob([n / 16777216 % 256, n / 65536 % 256, n / 256 % 256, n % 256])}
    let Png = {w, h -> 0z89504E470D0A1A0A0000000D49484452 + Be32(w) + Be32(h) + 0z0802000000}
    call writefile(Png(2000, 500), images . '/a.png')
    call writefile(Png(100, 60), images . '/b.png')
    call writefile(['not a png'], images . '/c.png')
    call s:start({'name': 'image', 'sources': [{'name': 'file', 'options': {'path': images}}]})
    call s:wait_lines('image', ['a.png', 'b.png', 'c.png'])
    call goda_fi#ui#do_action('preview', {'imageExts': ['PNG']})
    let pw = getwininfo(filter(range(1, winnr('$')),
          \ 'getwinvar(v:val, "&previewwindow")')->map('win_getid(v:val)')[0])[0]
    " (80x9 cells: 800x180 pixels; it is 720x180.)
    call s:check('image', [Img(), s:preview_lines(), pw.width, pw.height],
          \ [[['set', 1, pw.winrow, pw.wincol, v:null, 9]], [''], 80, 9])
    " (The preview window goes down.)
    topleft new
    doautocmd WinScrolled
    let pw = getwininfo(pw.winid)[0]
    call s:check('image moved', Img(), [['set', 1, pw.winrow, pw.wincol, v:null, 9]])
    close
    call win_gotoid(bufwinid(s:buf('image')))
    call Img()
    " Another cell: the width limits it (400x180 pixels).
    call goda_fi#ui#ff#_cell_pixels(5, 20)
    call s:check('image cell', Img(), [['del', 1], ['set', 2, pw.winrow, pw.wincol, 80, v:null]])
    call goda_fi#ui#ff#_cell_pixels(10, 20)
    call Img()
    " As large as it is.
    call cursor(2, 1)
    call goda_fi#ui#do_action('preview', {'imageExts': ['.png']})
    call s:check('image small', Img(), [['del', 3], ['set', 4, pw.winrow, pw.wincol, v:null, v:null]])
    " Not a PNG: the preview of the kind.
    call cursor(3, 1)
    call goda_fi#ui#do_action('preview', {'imageExts': ['.png']})
    call s:check('image not', [Img(), s:preview_lines()], [[['del', 4]], ['not a png']])
    call cursor(1, 1)
    call goda_fi#ui#do_action('preview', {'imageExts': ['.png']})
    call Img()
    call goda_fi#ui#do_action('quit')
    call s:check('image quit', Img(), [['del', 5]])
    call goda_fi#ui#ff#_cell_pixels(0, 0)
  endif

  " split floating: Neovim only (Vim splits).
  call s:start({'name': 'float', 'sources': ['file'], 'uiParams': {'ff': {'split': 'floating'}}})
  call s:wait('float open', {-> bufnr('%') == s:buf('float')})
  call s:check('floating', has('nvim') ? nvim_win_get_config(0).relative : 'editor', 'editor')
  call s:check('floating focus', bufnr('%'), s:buf('float'))
  call goda_fi#ui#do_action('quit')
  call s:check('floating closed', s:shown('float'), v:false)

  " filterInputFunc and filterUpdateCallback.
  call s:start({'name': 'rec', 'sources': ['filerec'], 'uiOptions': {'ff': {
        \ 'filterInputFunc': 'MyInput', 'filterInputOptsFunc': '',
        \ 'filterUpdateCallback': 'MyCallback'}}})
  call s:wait_lines('rec', s:all)
  call goda_fi#ui#do_action('openFilterWindow')
  call s:check('filterInputFunc', s:wait_lines('rec', ['sub/deep/d.md']), ['sub/deep/d.md'])
  call goda_fi#ui#do_action('quit')

  " A filterInputFunc that calls input() with the completion it is given.
  call s:start({'name': 'rec', 'sources': ['filerec'], 'uiOptions': {'ff': {
        \ 'filterInputFunc': 'WrappedInput', 'filterInputOptsFunc': '',
        \ 'filterUpdateCallback': ''}}})
  call s:wait_lines('rec', s:all)
  call feedkeys(":call goda_fi#ui#do_action('openFilterWindow')\<CR>.md\<CR>", 'xt')
  call s:check('wrapped input', s:wait_lines('rec', ['sub/deep/d.md']), ['sub/deep/d.md'])
  call s:check('wrapped input error', get(g:, 'wrapped_error', ''), '')
  call goda_fi#ui#do_action('quit')

  " expandInput: the input expanded by expand(); the filter shows it as
  " typed.
  let $GODA_FI_PAT = 'deep'
  call s:start({'name': 'exp', 'sources': ['filerec'], 'expandInput': v:true,
        \ 'input': '$GODA_FI_PAT'})
  call s:check('expandInput', s:wait_lines('exp', ['sub/deep/d.md']), ['sub/deep/d.md'])
  call s:wait('expandInput status', {-> &l:statusline =~# ' \$GODA_FI_PAT$'})
  call s:check('expandInput status', &l:statusline =~# ' \$GODA_FI_PAT$', 1)
  call feedkeys(":call goda_fi#ui#do_action('openFilterWindow')\<CR>"
        \ . "\<C-u>$GODA_FI_PAT/d\<CR>", 'xt')
  call s:check('expandInput filter', s:wait_lines('exp', ['sub/deep/d.md']), ['sub/deep/d.md'])
  call goda_fi#redraw('exp', {'input': '$GODA_FI_NONE_SUCH_X'})
  call s:check('expandInput none', s:wait_lines('exp', ['']), [''])
  call goda_fi#ui#do_action('quit')

  " Actions of the configuration that call Vim functions, of a kind, a
  " source and a UI.
  call s:start({'name': 'custom', 'sources': ['file']})
  call s:wait_lines('custom', ['a.txt', 'b.go', 'msg.log', 'sub/'])
  call s:check('custom names', index(goda#request('fi', 'itemActionNames', 'custom',
        \ [goda_fi#ui#get_item().__id]), 'mark') >= 0, 1)
  call goda_fi#ui#do_action('itemAction', {'name': 'mark', 'params': {'x': 1}})
  call s:check('custom kind', get(g:, 'marked', []), ['custom', {'x': 1}, ['a.txt']])
  " Persist: shown again (closed before the action).
  call s:wait('custom persist', {-> bufnr('%') == s:buf('custom')})
  call goda_fi#ui#do_action('hello')
  call s:check('custom ui', get(g:, 'ui_hello', []), ['a.txt'])
  if executable('rg')
    call cursor(4, 1)
    call goda_fi#ui#do_action('itemAction', {'name': 'grep'})
    call s:wait('custom grep', {-> s:shown('custom')
          \ && join(s:lines('custom')) =~# 'two words'})
    call s:check('custom grep', join(s:lines('custom')) =~# 'c\.txt:2:5: two words', 1)
    call goda_fi#pop('custom')
    call s:check('custom pop', s:wait_lines('custom', ['a.txt', 'b.go', 'msg.log', 'sub/']),
          \ ['a.txt', 'b.go', 'msg.log', 'sub/'])
  endif
  call goda_fi#ui#do_action('quit')

  " A session started from the window of another (a mapping pressed twice):
  " its actions go to the window that one was started from, and a floating
  " window of it closes.
  only!
  enew
  let first = win_getid()
  let split = has('nvim') ? 'floating' : 'horizontal'
  call s:start({'name': 'outer', 'sources': ['file'], 'uiParams': {'ff': {'split': split}}})
  call s:wait_lines('outer', ['a.txt', 'b.go', 'msg.log', 'sub/'])
  let outer = bufwinid(s:buf('outer'))
  call win_gotoid(outer)
  call s:start({'name': 'inner', 'sources': ['file'], 'uiParams': {'ff': {'split': split}}})
  call s:wait_lines('inner', ['a.txt', 'b.go', 'msg.log', 'sub/'])
  call s:check('nested focus', bufnr('%'), s:buf('inner'))
  call s:check('nested outer', win_id2win(outer) > 0, has('nvim') ? 0 : 1)
  call goda_fi#ui#do_action('itemAction')
  call s:check('nested opened', [win_getid() == first, s:rel('%')], [1, 'a.txt'])
  call s:check('nested inner', s:shown('inner'), v:false)
  if s:shown('outer')
    call goda_fi#ui#do_action('quit', {}, 'outer')
  endif
  only!
  " The filer (a UI of ff) the same.
  enew
  let first = win_getid()
  call s:start({'name': 'fouter', 'ui': 'filer', 'sources': ['file'],
        \ 'uiParams': {'filer': {'split': split}}})
  call s:wait('fouter', {-> index(s:flines('fouter'), 'a.txt') >= 0})
  let outer = bufwinid(bufnr('goda-fi-filer-fouter'))
  call win_gotoid(outer)
  call s:start({'name': 'finner', 'ui': 'filer', 'sources': ['file'],
        \ 'uiParams': {'filer': {'split': split}}})
  call s:wait('finner', {-> index(s:flines('finner'), 'a.txt') >= 0})
  call s:check('filer nested focus', bufname('%'), 'goda-fi-filer-finner')
  call cursor(index(s:flines('finner'), 'a.txt') + 1, 1)
  call goda_fi#ui#do_action('itemAction', {'name': 'open'})
  call s:check('filer nested opened',
        \ [win_getid() == first, s:rel('%'), win_id2win(outer) > 0],
        \ [1, 'a.txt', has('nvim') ? 0 : 1])
  if bufwinid(bufnr('goda-fi-filer-fouter')) > 0
    call goda_fi#ui#do_action('quit', {}, 'fouter')
  endif
  only!
  " A filer of split "no" started from the window of ff takes it; from a
  " float, the window that one was started from (the float closes).
  enew
  let first = win_getid()
  call s:start({'name': 'ffno', 'sources': ['file'], 'uiParams': {'ff': {'split': split}}})
  call s:wait_lines('ffno', ['a.txt', 'b.go', 'msg.log', 'sub/'])
  let outer = bufwinid(s:buf('ffno'))
  call win_gotoid(outer)
  call s:start({'name': 'fno', 'ui': 'filer', 'sources': ['file'],
        \ 'uiParams': {'filer': {'split': 'no'}}})
  call s:wait('fno', {-> index(s:flines('fno'), 'a.txt') >= 0})
  let place = has('nvim') ? first : outer
  call s:check('filer no window', win_getid() == place, 1)
  call s:check('filer no ff', s:shown('ffno'), v:false)
  call cursor(index(s:flines('fno'), 'a.txt') + 1, 1)
  call goda_fi#ui#do_action('itemAction', {'name': 'open'})
  call s:check('filer no opened', [win_getid() == place, s:rel('%')], [1, 'a.txt'])
  call s:check('filer no windows', winnr('$'), has('nvim') ? 1 : 2)
  only!

  " goda_fi#ui#save_cmaps(): the maps of the filter, and back.
  cnoremap <C-f> global-f
  call goda_fi#ui#save_cmaps(['<C-f>', '<C-g>'])
  cnoremap <C-f> filter-f
  cnoremap <buffer> <C-g> filter-g
  call goda_fi#ui#restore_cmaps()
  call s:check('restore_cmaps', [maparg('<C-f>', 'c'), maparg('<C-g>', 'c')], ['global-f', ''])
  cunmap <C-f>

  " The binary stopped (or exited): the next start starts it again.
  call goda#stop('fi')
  call s:check('stopped', goda#is_running('fi'), 0)
  call s:start({'name': 'again', 'sources': ['file']})
  call s:check('restarted', s:wait_lines('again', ['a.txt', 'b.go', 'msg.log', 'sub/']),
        \ ['a.txt', 'b.go', 'msg.log', 'sub/'])
  call goda_fi#ui#do_action('quit')

  if !has('win32')
    " Items that come later and are sorted before the first ones: the
    " cursor stays on the first line while they come (not on the item it was
    " put on, which goes down).
    call s:start({'name': 'stream', 'sources': ['fileexternal'],
          \ 'sourceParams': {'fileexternal': {'cmd':
          \   ['sh', '-c', 'echo msg.log; sleep 1; echo a.txt; echo b.go']}},
          \ 'sourceOptions': {'fileexternal': {'sorters': ['sorteralpha']}}})
    call s:wait_lines('stream', ['msg.log'])
    call s:check('stream first', s:wait_lines('stream', ['a.txt', 'b.go', 'msg.log']),
          \ ['a.txt', 'b.go', 'msg.log'])
    call s:check('stream cursor', line('.'), 1)
    call goda_fi#ui#do_action('quit')
    " Moved while they come: it stays on its item.
    call s:start({'name': 'stream2', 'sources': ['fileexternal'],
          \ 'sourceParams': {'fileexternal': {'cmd':
          \   ['sh', '-c', 'echo msg.log; echo b.go; sleep 1; echo a.txt']}},
          \ 'sourceOptions': {'fileexternal': {'sorters': ['sorteralpha']}}})
    call s:wait_lines('stream2', ['b.go', 'msg.log'])
    call cursor(2, 1)
    call s:wait_lines('stream2', ['a.txt', 'b.go', 'msg.log'])
    call s:check('stream moved', getline('.'), 'msg.log')
    call goda_fi#ui#do_action('quit')
  endif

  " goda_fi#select(): the callback gets the item chosen and its index.
  let got = []
  let Got = {item, index -> add(got, [item, index])}
  call goda_fi#select(['apple', 'banana', 'cherry'], {'prompt': 'Fruit: '}, Got)
  call s:check('select lines', s:wait_lines('select', ['apple', 'banana', 'cherry']),
        \ ['apple', 'banana', 'cherry'])
  call goda_fi#ui#do_action('cursorNext')
  call goda_fi#ui#do_action('itemAction')
  call s:wait('select chosen', {-> !empty(got)})
  call s:check('select chosen', got, [['banana', 2]])
  call s:check('select closed', s:shown('select'), v:false)
  " Items of any type, with format_item: the item itself is given.
  let got = []
  call goda_fi#select([{'n': 1}, {'n': 2}], {'format_item': {v -> 'n' . v.n}}, Got)
  call s:wait_lines('select', ['n1', 'n2'])
  call goda_fi#ui#do_action('itemAction')
  call s:wait('select format_item', {-> !empty(got)})
  call s:check('select format_item', got, [[{'n': 1}, 1]])
  " None chosen: the quit action, or the window closed.
  let got = []
  call goda_fi#select(['a', 'b'], {}, Got)
  call s:wait_lines('select', ['a', 'b'])
  call goda_fi#ui#do_action('quit')
  call s:wait('select quit', {-> !empty(got)})
  call s:check('select quit', got, [[v:null, 0]])
  let got = []
  call goda_fi#select(['a', 'b'], {}, Got)
  call s:wait_lines('select', ['a', 'b'])
  call s:wait('select shown', {-> bufnr('%') == s:buf('select')})
  close
  call s:wait('select close', {-> !empty(got)})
  call s:check('select close', got, [[v:null, 0]])
  " Another call while one waits: that one gets none, once.
  let got = []
  call goda_fi#select(['a', 'b'], {}, Got)
  call s:wait_lines('select', ['a', 'b'])
  let got2 = []
  call goda_fi#select(['c', 'd'], {}, {item, index -> add(got2, [item, index])})
  call s:wait_lines('select', ['c', 'd'])
  call s:check('select again', got, [[v:null, 0]])
  call goda_fi#ui#do_action('cursorNext')
  call goda_fi#ui#do_action('itemAction')
  call s:wait('select again chosen', {-> !empty(got2)})
  call s:check('select again chosen', [got, got2], [[[v:null, 0]], [['d', 2]]])
  " vim.ui.select() of Neovim: Lua values, nil when none is chosen.
  if has('nvim')
    lua vim.ui.select = require('goda_fi.select').ui_select
    lua _G.goda_fi_select = {}
    let Lua = {-> luaeval('_G.goda_fi_select')}
    lua vim.ui.select({ { n = 1 }, { n = 2 } }, { prompt = 'N: ',
          \ format_item = function(v) return 'item ' .. v.n end },
          \ function(item, idx) table.insert(_G.goda_fi_select, { item.n, idx }) end)
    call s:wait_lines('select', ['item 1', 'item 2'])
    call goda_fi#ui#do_action('cursorNext')
    call goda_fi#ui#do_action('itemAction')
    call s:wait('ui.select', {-> !empty(Lua())})
    call s:check('ui.select', Lua(), [[2, 2]])
    lua _G.goda_fi_select = {}
    lua vim.ui.select({ 'x' }, {}, function(item, idx)
          \ table.insert(_G.goda_fi_select, { item == nil, idx == nil }) end)
    call s:wait_lines('select', ['x'])
    call goda_fi#ui#do_action('quit')
    call s:wait('ui.select none', {-> !empty(Lua())})
    call s:check('ui.select none', Lua(), [[v:true, v:true]])
  endif

  " Errors are told.
  call s:check('start fails', goda_fi#start({'name': 'bad', 'sources': ['nosuch']}), v:false)
  call s:check('unknown source', s:shown('bad'), v:false)
endfunction

try
  call s:run()
catch
  call add(s:errors, v:throwpoint . ': ' . v:exception)
endtry
" Nothing in the log either: an error in a notification is only there.
call s:check('log', goda#log(), [])
call writefile(s:errors + (empty(s:errors) ? ['ok'] : []) + goda#log(), s:result)
call goda#stop()
qall!
