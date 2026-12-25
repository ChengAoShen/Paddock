# 界面换到 mygo 1.0：怎么写

主人定的（2026-12-23）：不做转接层，代码整理清楚，完整改写。`paddock/mygo1` 的 `oldui` 只作参考，不搬代码。
先读 mygo 的 `docs/ui/views.md`、`data.md`、`styling.md`、`migration.md`、`testing.md`（在 `go list -m -f '{{.Dir}}' github.com/egoist/mygo` 里）。

## 状态
- 视图只跑一次。会变的东西都是信号；画面只绑定自己显示的那部分。
- App 的数据是信号：工作区一份（`a.Workspace()` 用 `Get` 读），界面设置一份，各查询各一份。后台协程只经 `a.Update` 写。
- 工作区每次都是新指针：不要把整个工作区当 `DynamicOn` 的键。先用 `NewMemo`/`NewMemoFunc` 取出要显示的部分（能比较的值），再绑定。
- 列表用 `ui.For`/`ui.ForStore`/`ui.List`，键是 id。每次数据更新不能丢掉滚动位置、焦点、正在输入的字。
- 页面状态结构体里放信号，`StateOf` 建一次。memo 属于建它的组件，不放进长期的结构体。
- `ui.Dynamic` 只用在小块上。整页、整张卡片包一个 `Dynamic` 等于旧写法，不允许。

## 控件
- 控件在 `kit`（和 `nui` 的公共控件）里只有一份；页面不自己画按钮、标签、弹出面板、行、卡片。重复的合并，没人用的删。
- 点击用 `OnClick` 等回调作参数或链式方法，不返回“这一帧被点了”。
- 悬停、按下、选中用样式状态（`s.Hover` 等）。颜色来自主题标记，深浅色自动跟随。
- 弹出面板共用一个：锚点、边距、最大高度、Esc 和点外面关闭都一致，打开时不跳。

## 顺序和提交
1. `app/nui` 根目录和 `kit`（地基）。2. 汇报、设备、设置、me。3. 额度、路由、Agent 程序、计划、交付物、扩展、对话列表。4. 总览、看板、关系图。5. 对话页、查看器。6. 手机外壳、引导、`app/*.go`。
- 没改完的包编译不过，先不在 `app` 里引入；不加垫片。
- 每个包改完：`go vet` 过，测试改好并通过，没有剩下的 `TODO(mygo 1.0)`，`mygo vet` 对它无发现，测试里 `Tester.Untracked()` 为空。
- 画面和 0.0.26 一样，除非计划第三步点名要改。对比：`b204a978` 是旧引擎的最后一版。

## 每页改写时一并做
先读 `docs/UI-REVIEW-0.0.27.md` 里这一页的条目。只动代码的建议直接做；会改变界面或删功能的，只做主人已同意的编号。没人用的代码、只为已删功能存在的测试和文案一并删掉。

## 页面用的 API（旧 → 新）

地基（`nui`、`kit`）已改完。只看这一节就能改页面；照抄的样子在最后，也在 `app/nui/example_page_test.go`（能编译、有测试）。

### 规矩
- `View(p)` 对每个路径只跑一次。会变的一律用函数、信号或 memo 传进去；在函数体里直接 `Get` 就是只读一次，测试会报。
- 只想读一次：处理函数里照常读；函数体里用 `Peek` 或 `ui.Untrack`。
- 选中态写 `s.When(on, …)`；同一元素有 `s.Hover` 底色时，`When` 里也要写一份 `s.Hover`，不然悬停会盖住选中。
- 在 `Children` 里要用外层元素本身，先 `ui.Box().Ref(&el)` 再 `Children`；`el = ui.Box().Children(…)` 在里面还是空的。
- 数据隐藏时不动：给 `Pick`/`Load`/`WatchUsage` 传 `p`，不要传 `p.App`；路由器藏起来的页面就不重算、不重读。

### 数据
| 旧 | 新 |
|---|---|
| `w := p.Workspace()`，每帧用 | `nui.Pick(p, func(w) T)`（能用 `==` 比的值）、`nui.PickList(p, func(w) []T)`（列表，深比较），拿到的是 memo |
| `for _, a := range w.Agents { 行 }` | `ui.For(list, id, func(a) { 行 })`；行里有输入框或菜单要留住时用 `ui.ForStore` |
| `d := nui.Load(p.App, key, fetch); if !d.Ready` | `d := nui.Load(p, key, fetch)`（组件里建一次）；`nui.LoadedView(d, func() { … })`，或 `d.Ready()`、`d.Value()`、`d.Get().Err` |
| `LoadLatest(a, slot, key, fetch)` | `nui.LoadLatest(p, func() (string, nui.Fetch[T]) { … })`，键 `""` 不读 |
| `a.Settle(key, v, d)` | `nui.Settled(a, text.Get, nui.SearchDelay)` |
| `a.Reload(key)`、`a.Do`、`a.DoErr`、`a.Background`、`a.Update` | 不变。协程改信号只经 `a.Update` |
| 自己写 busy/err 再起协程 | `act := nui.NewAction(a)`；`act.Run(fn, then)`、`act.Busy`、`act.ErrorLine()` |
| `StateOf` 里放普通字段 | 放信号（`*ui.Signal[T]`）；memo 不放进去 |
| `FormSync.Begin/Watch/End` | `f := nui.NewForm(nui.FormOpts[T]{Remote, Save})`；`f.Text(…)` 给输入框，`f.Watch(输入框)`，`f.Get()`、`f.Edit(…)` |
| `Chosen`、`Choose` | 不变，`Chosen` 在绑定里读 |
| `a.SessionShown(id)` 每帧调 | `a.SessionShown(p, id)` 建一次 |
| `nui.Room(e, key, inset)`、`PageRoom()`、`WindowHeight()` | `p.Room(e, inset)`（返回函数）、`p.Width()`、`p.WindowHeight()` |
| `CardGridIn(…, inset)` | `CardGrid(minW, maxCols, gap)`，列数由样式算 |

### 控件
会改值的控件都是「显示什么，选了做什么」：`(值, …, set)`。值是字符串/布尔、函数、信号或 memo；`set` 为 `nil` 时值必须是信号，直接写它。

| 旧 | 新 |
|---|---|
| `Btn(…).Clicked()`、`IconBtn(…).Clicked()` | `.OnClick(func() { … })`；文字、图标、`Disabled` 都可以给函数 |
| `Toggle(&on).Changed()` | `Toggle(on, set)`；`CheckBox(on, label, set)`（`SquareCheck` 并进来了） |
| `Seg(&v, opts)`、`kit.Segmented` | `Seg(v, opts, set)`、`kit.Segmented(v, opts, set)` |
| `Dropdown(&v, opts, o)` | `Dropdown(v, opts, o, set)`；`MultiDropdown(vals, opts, 占位, o, set)` |
| `TextBox(&s, ph).Submitted()` | `TextBox(sig, ph).OnSubmit(fn)`，再 `.Style(…)`；`TextAreaBox`、`SearchField(sig, ph)` 一样 |
| `TimeBox(&t, label)` | `TimeBox(func() time.Time, label, set)` |
| `ModelPicker`、`ZonePicker`、`ModePicker`、`SeatPicker` | 值换成函数或信号，最后一个参数是 `set` / `pick` |
| `Badge(n)`、`Count(n)`、`FillBar`、`LoadBar` | 数可以给函数 |
| `kit.ListRow()`、`Node`、`Thumb`、`CardButton` 的 `Clicked` | `.OnClick`；`WidgetHead(…, n func() int, …)` 返回标题按钮 |
| `kit.Stat(num, col, "a", "b")` | 后面几行是函数：`func() string` |
| `nui.Beside(a, el, id)`、`CmdClick(el)`、`a.OpenAgent(el, ag)` | 去掉 `el`，只在 `OnClick` 里调 |
| `DropFiles(e)` 返回值 | `DropFiles(e, over, take)`；`Attachments` 用 `NewAttachments()` 建 |
| `FolderPicker{}`、`Dialog(p, w)` | `NewFolderPicker(p)`；`Buttons(device, start, use)`、`Open(…)`，列表自己开对话框 |
| `MiniComposer{}` | `NewMiniComposer()`；`Draw(p, 占位, working, busy, send, stop)` |
| `kit.Viewer{Open, Ref}` | `kit.NewViewer()`；`Show`、`IsOpen()`、`Ref()`；`Load` 返回读图的函数 |
| `approvals.Queue(p, w, o)`、`Item(p, w, ap)`、`Phone(p, w)` | 去掉 `w` |

「＋ New」菜单的位置只有一个给法：`NewAt.Anchor`（窗口坐标的矩形）。

- 按钮打开的：`p.App.OpenNew(nui.NewAt{…, Anchor: b.Bounds()})`；加下级 Agent：`nui.AddAgentUnder(a, id, b.Bounds())`（多了第三个参数）。
- 从菜单项打开的：用打开这个菜单的按钮，`Anchor: m.From()`（`Menu.From`，右键菜单是被右键的那一行）。`App.NodeMenu`、`App.ProjectMenu` 已经这样做，页面不用管。
- 不带 `Anchor` 只留给 ⌘N 和命令面板：开在窗口顶部中间。
- `newmenu` 画面板时按这个矩形放：贴着它的下边，下方放不下就翻到上方（`ui.PopoverBase` 锚在一个同样大小、不接输入的空盒子上即可）。

其他换了参数的：`WatchUsage(p)`、`MachineHome(p, device, dir)`（返回函数）、`PhoneSecretaryRow(p)`、`a.PairBlock(p)`、`a.RequestPairPaste()`、`PairLinkRow(code, 按钮, busy, focus, send)`、`kit.GoalCard(p, g, compact)`、`kit.GoalsStrip(p, n)`、`approvals.HandledItem(p, ap, phone)`、`a.HoverCard(el, id)`、`Highlight(text, q, 样式)`、`FileChip(名, 大小, remove)`；`FormSyncDelay` 叫 `FormDelay`。

颜色照旧 `k := nui.Tok()`，是普通值，自己跟随深浅色和强调色，不用绑定。没有 `k.Dark` 了：两套颜色写 `s.LightDark(浅, 深)`。强调色一族只能 `.Alpha`，不能 `.Mix`。

### 弹出的东西
| 旧 | 新 |
|---|---|
| `el.PopoverMenuButton(func(m *ui.Menu), nui.MenuLook(…))` | `nui.MenuButton(el, func(m *nui.Menu) { … }, nui.MenuEnd)`（最后一个可省：靠右对齐） |
| `el.PopoverMenu(…, nui.ContextLook())` | `nui.ContextMenu(el, func(m *nui.Menu) { … })` |
| `if MenuLine(m.Item(x), icon, x, sub).Chosen()` | `m.Item(x).Icon(icon).Sub(sub).OnClick(…)`；分组 `m.Group(标题)`，打开时才读状态 |
| `kit.Popover(b, &open, o, body)` | `kit.Popover(b, open, o, func(done func()) { … })`，唯一的浮动面板 |
| `Modal/SheetDialog/Drawer/Sheet(&open, …)`、`ui.AlertDialog`、自己画的弹窗 | 只有四种：提问 `a.Confirm(nui.Question{…})`、表单 `nui.Modal`、右侧抽屉 `kit.Drawer`、手机底部 `kit.Sheet`。`open` 是信号；`body`、`foot` 收 `done` 关闭；`nui.Busy` 可给函数。底部用 `nui.DialogFoot`：先取消，后确定，都在右边；会丢东西的确定用 `nui.BtnDestroy` |
| 一份「打开了没有」的状态加一个 Overlay 钩子 | 在处理函数里 `p.OpenDialog(func(open) { nui.Modal(open, …) })`，状态写在里面，关了就没了；换到别的页面它也跟着关（不属于某一页的用 `a.OpenDialog`） |
| `a.sheetAsk…` 一类的确认 | `a.Ask(话, 按钮, do)` |
| `NewMenuLayer(p)` + `TakeNewAsk` | `NewMenuLayer(p, at, done)`，被要求时才建 |

### 页面和窗口
- `p.SetTitle(func() string)`；`p.BarAction` 跟着组件走，组件没了按钮就没了；`LeadChip(p)` 不变。
- 手机外壳选了标签要调 `a.TabChosen(path)`，并让那个窗口重画一次（动的点从那时起再动）。
- `TerminalDock` 的 `DockTabs`、`DockOpen` 要读信号，`Backend` 的设置变化照旧发事件。

### 测试
- `nui.New(…, Options{Sync: true})` 当场就读工作区；要别的语言或设置，先 `b.SaveSettings` 再 `New`。
- 菜单是画出来的：`tt.RightClick(行)` 再 `tt.Click(项)`，没有 `ChooseMenuItem`。
- 结尾查 `Untracked`、`OwnedWrites`、`StaticEffects`、`DisposedMemos` 都为空。
- 画真页面的测试在 `app/nui/pagetest`（引入 `pages/all`）；只关一个页面的，放那个页面的包里。
- 截图：`NUI_SHOTS=目录 go test ./nui -run 'FrameShots|WidgetShots'`。

### 一个页面
```go
func init() {
	nui.Register(nui.PageDef{Head: "example", Title: "Example", MaxWidth: 760, View: examplePage})
}

// exampleState outlives the page: what the person typed is there again.
type exampleState struct{ query *ui.Signal[string] }

func examplePage(p *nui.Page) {
	k := nui.Tok()
	st := nui.StateOf(p.App, "example", func() *exampleState { return &exampleState{ui.NewSignal("")} })
	list := nui.PickList(p, func(w *client.Workspace) []client.Agent {
		return filterAgents(w.Agents, st.query.Get())
	})
	rules := nui.Load(p, "example:rules", func(ctx context.Context, src client.Source) (int, error) { return 3, nil })
	nui.PageHead(nui.T("Example"), func() string { return nui.T("{0} agents", len(list.Get())) }, func() {
		nui.Btn(nui.T("New…"), "plus", nui.BtnPrimary, nui.BtnSm).OnClick(func() { p.App.OpenNew(nui.NewAt{}) })
	})
	nui.SearchField(st.query, nui.T("Search"))
	nui.CardList(func() {
		nui.SettingRow(nui.T("Notify when done"), "", func() {
			nui.Toggle(func() bool { return p.App.Settings().Notify.Done }, func(on bool) {
				p.App.SaveSettings(func(s *nui.Settings) { s.Notify.Done = on })
			}).Label(nui.T("Notify when done"))
		})
	})
	nui.LoadedView(rules, func() { ui.Textf("%d rules", ui.NewMemo(rules.Value)) })
	ui.Show(func() bool { return len(list.Get()) == 0 }, func() { nui.Empty(nui.T("No agents yet"), nil) })
	ui.For(list, func(a client.Agent) string { return a.ID }, func(a client.Agent) {
		row := kit.ListRow().Style(s.Hover(s.TextColor(k.AccentInk))).Label(a.Name).Children(func() {
			nui.Mark(a.Icon, a.ProgramName, 18)
			ui.Text(nui.RoleName(a)).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			nui.StatusDot(a.Shown(), 7)
		}).OnClick(func() { p.App.OpenAgent(a) })
		nui.ContextMenu(row, p.App.NodeMenu(nui.NodeOfAgent(ui.Untrack(p.Workspace), a)))
	})
}

```
