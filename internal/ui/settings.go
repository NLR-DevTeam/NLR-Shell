package ui

import (
	"image"
	"image/color"
	"strconv"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"nlrshell/internal/store"
)

type settingsCategory int

const (
	settingsAppearance settingsCategory = iota
	settingsGeneral
	settingsTerminal
	settingsFiles
	settingsMonitor
	settingsCategoryCount
)

var settingsCategories = [settingsCategoryCount]struct {
	title string
	icon  *widget.Icon
}{
	settingsAppearance: {"外观", icImage},
	settingsGeneral:    {"通用", icSettings},
	settingsTerminal:   {"终端", icTerminal},
	settingsFiles:      {"文件", icFolder},
	settingsMonitor:    {"监控", icActivity},
}

var appearanceChoices = [...][2]string{
	{store.AppearanceSystem, "跟随系统"},
	{store.AppearanceDark, "深色模式"},
	{store.AppearanceLight, "浅色 · 深色终端"},
	{store.AppearanceLightTerm, "浅色 · 浅色终端"},
}

var accentChoices = [][2]string{
	{store.AccentGreen, "NLR 绿"},
	{store.AccentBlue, "联创蓝"},
	{store.AccentOrange, "氢软橙"},
}

var rightClickChoices = [][2]string{
	{store.RightClickPaste, "粘贴命令"},
	{store.RightClickPasteConfirm, "粘贴命令，且在粘贴多行时提示"},
	{store.RightClickMenu, "显示终端右键菜单"},
	{store.RightClickNone, "不处理"},
}

type settingsPageScroll struct {
	list widget.List
	fade listFade
}

type settingsInput struct {
	field      *Field
	save       func()
	valueRange string
	rangeAt    time.Time
	combo      bool
	press      bool
}

type settingsDialog struct {
	fontSize, scrollback, interval, downloadDir Field
	fontFamily, cjkFont, emojiFont              fontCombo
	copySel, commandBar, follow, hidden         widget.Bool
	closeOnExit, recentOrder                    widget.Bool
	confirmExit, animations                     widget.Bool
	browseClk                                   widget.Clickable
	closeClk                                    widget.Clickable
	blur                                        bool
	inputs                                      []settingsInput
	notice                                      toast

	category   settingsCategory
	categoryAt time.Time
	navFrom    [settingsCategoryCount]float32
	nav        [settingsCategoryCount]widget.Clickable
	sidebar    settingsPageScroll
	pages      [settingsCategoryCount]settingsPageScroll

	appearanceClk            [len(appearanceChoices)]widget.Clickable
	accentClk, rightClickClk widget.Clickable
	bgPickClk, bgClearClk    widget.Clickable
}

func newSettingsDialog(a *App) *settingsDialog {
	s := a.set
	def := store.DefaultSettings()
	d := &settingsDialog{}
	number := func(f *Field, label string, lo, hi int, get func(store.Settings) int, set func(*store.Settings, int)) {
		f.Editor.Filter = "0123456789"
		f.Hint = strconv.Itoa(get(def))
		f.SetText(strconv.Itoa(get(s)))
		valueRange := formatSettingNumber(lo) + "-" + formatSettingNumber(hi)
		d.inputs = append(d.inputs, settingsInput{field: f, valueRange: valueRange, save: func() {
			text := f.Text()
			current := get(a.set)
			if text == strconv.Itoa(current) {
				return
			}
			value, err := strconv.Atoi(text)
			if err != nil || value < lo || value > hi {
				f.SetText(strconv.Itoa(current))
				d.notice = newToast(toastError, label+"须为 "+valueRange)
				a.host.Invalidate()
				return
			}
			if normalized := strconv.Itoa(value); text != normalized {
				f.SetText(normalized)
			}
			if value != current {
				saveSettings(a, func(s *store.Settings) { set(s, value) })
			}
		}})
	}
	number(&d.fontSize, "字号", 8, 40, func(s store.Settings) int { return int(s.FontSize) }, func(s *store.Settings, n int) { s.FontSize = float32(n) })
	number(&d.scrollback, "回滚行数", 100, 1000000, func(s store.Settings) int { return s.Scrollback }, func(s *store.Settings, n int) { s.Scrollback = n })
	number(&d.interval, "监控间隔", 1, 60, func(s store.Settings) int { return s.MonitorInterval }, func(s *store.Settings, n int) { s.MonitorInterval = n })

	text := func(f *Field, combo *fontCombo, value func(*store.Settings) *string, fallback string) {
		f.SetText(*value(&s))
		save := func() {
			current := *value(&a.set)
			next := strings.TrimSpace(f.Text())
			if next == "" {
				next = fallback
				if next == "" {
					next = current
				}
			}
			if next != f.Text() {
				f.SetText(next)
			}
			if next != current {
				saveSettings(a, func(s *store.Settings) { *value(s) = next })
			}
		}
		if combo != nil {
			combo.commit = func(gtx layout.Context) {
				save()
				gtx.Execute(key.FocusCmd{})
			}
		}
		d.inputs = append(d.inputs, settingsInput{field: f, save: save, combo: combo != nil})
	}
	text(&d.fontFamily.Field, &d.fontFamily, func(s *store.Settings) *string { return &s.FontFamily }, def.FontFamily)
	text(&d.cjkFont.Field, &d.cjkFont, func(s *store.Settings) *string { return &s.CJKFont }, def.CJKFont)
	text(&d.emojiFont.Field, &d.emojiFont, func(s *store.Settings) *string { return &s.EmojiFont }, def.EmojiFont)
	text(&d.downloadDir, nil, func(s *store.Settings) *string { return &s.DownloadDir }, "")
	d.copySel.Value, d.commandBar.Value, d.follow.Value, d.hidden.Value = s.CopyOnSelect, s.CommandBar, s.FollowCwd, s.ShowHidden
	d.closeOnExit.Value = s.CloseOnExit
	d.confirmExit.Value, d.animations.Value = s.ConfirmExit, s.Animations
	d.recentOrder.Value = !a.st.ManualOrder()
	return d
}

func formatSettingNumber(n int) string {
	digits := strconv.Itoa(n)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}

func (d *settingsDialog) Cancel(a *App) {
	d.Submit(a)
	a.Close(d)
}

// Single-line editors handle Enter themselves so Enter can finish editing
// without closing the dialog.
func (*settingsDialog) Multiline() bool { return true }

func (d *settingsDialog) selectCategory(category settingsCategory, at time.Time, progress float32) {
	if category != d.category {
		for i := range d.navFrom {
			d.navFrom[i] = d.navSelection(settingsCategory(i), progress)
		}
		d.fontFamily.open, d.cjkFont.open, d.emojiFont.open = false, false, false
		d.category, d.categoryAt = category, at
	}
}

func (d *settingsDialog) navSelection(category settingsCategory, progress float32) float32 {
	weight := d.navFrom[category] * (1 - progress)
	if category == d.category {
		weight += progress
	}
	return weight
}

func (d *settingsDialog) Submit(_ *App) {
	for _, input := range d.inputs {
		input.save()
	}
}

func saveSettings(a *App, update func(*store.Settings)) {
	before := a.set
	a.updateSettings(update)
	s := a.set
	if s.Appearance != before.Appearance || s.Accent != before.Accent {
		a.applyTheme()
	}
	if s.Background != before.Background {
		a.loadBackground()
	}
	if s.FontFamily != before.FontFamily || s.CJKFont != before.CJKFont || s.EmojiFont != before.EmojiFont {
		a.th.SetFonts(s.FontFamily, s.CJKFont, s.EmojiFont)
	}
	for _, t := range a.sessionViews() {
		if s.Scrollback != before.Scrollback {
			t.sess.Term.SetScrollback(s.Scrollback)
		}
		if s.MonitorInterval != before.MonitorInterval {
			t.sess.SetMonitorInterval(time.Duration(s.MonitorInterval) * time.Second)
		}
		if s.ShowHidden != before.ShowHidden {
			t.files.rebuild()
		}
	}
	a.Flush()
	a.host.Invalidate()
}

func settingsPressed(gtx layout.Context, tag event.Tag) bool {
	pressed := false
	for {
		e, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press})
		if !ok {
			return pressed
		}
		p := e.(pointer.Event)
		if p.Kind == pointer.Press && (p.Source == pointer.Touch || p.Buttons.Contain(pointer.ButtonPrimary)) {
			pressed = true
		}
	}
}

func (d *settingsDialog) events(gtx layout.Context, a *App) {
	if !gtx.Enabled() {
		return
	}
	pressedInput := false
	for i := range d.inputs {
		input := &d.inputs[i]
		if settingsPressed(gtx, &input.press) {
			pressedInput = true
		}
		focused := gtx.Focused(&input.field.Editor)
		if input.combo && focused {
			continue // The font dropdown also uses the editor's change events.
		}
		submitted, _ := input.field.Events(gtx)
		if submitted || !focused {
			input.save()
		}
		if submitted {
			gtx.Execute(key.FocusCmd{})
		}
	}
	finishEditing := func() {
		for _, input := range d.inputs {
			input.field.Events(gtx)
			input.save()
		}
		d.fontFamily.open, d.cjkFont.open, d.emojiFont.open = false, false, false
		gtx.Execute(key.FocusCmd{})
	}
	if settingsPressed(gtx, &d.blur) && !pressedInput {
		finishEditing()
	}
	for category := range d.nav {
		if d.nav[category].Clicked(gtx) {
			finishEditing()
			d.selectCategory(settingsCategory(category), gtx.Now, a.animIn(gtx, d.categoryAt, animPanel))
		}
	}
	for i, choice := range appearanceChoices {
		if d.appearanceClk[i].Clicked(gtx) && choice[0] != a.set.Appearance {
			finishEditing()
			saveSettings(a, func(s *store.Settings) { s.Appearance = choice[0] })
		}
	}
	if d.closeClk.Clicked(gtx) {
		finishEditing()
		a.Close(d)
		return
	}
	changed := false
	for _, b := range []*widget.Bool{&d.copySel, &d.commandBar, &d.follow, &d.hidden, &d.closeOnExit, &d.confirmExit, &d.animations} {
		if b.Update(gtx) {
			changed = true
		}
	}
	if changed {
		finishEditing()
		saveSettings(a, func(s *store.Settings) {
			s.CopyOnSelect, s.CommandBar, s.FollowCwd, s.ShowHidden = d.copySel.Value, d.commandBar.Value, d.follow.Value, d.hidden.Value
			s.CloseOnExit, s.ConfirmExit, s.Animations = d.closeOnExit.Value, d.confirmExit.Value, d.animations.Value
		})
	}
	if d.recentOrder.Update(gtx) {
		finishEditing()
		a.st.SetManualOrder(!d.recentOrder.Value)
		a.home.refresh()
	}
	if d.browseClk.Clicked(gtx) {
		finishEditing()
		pickFolder(a, "选择默认下载位置", func(dir string) {
			d.downloadDir.SetText(dir)
			saveSettings(a, func(s *store.Settings) { s.DownloadDir = dir })
		})
	}
	if d.accentClk.Clicked(gtx) {
		finishEditing()
		a.choiceMenu(accentChoices, a.set.Accent, func(value string) {
			saveSettings(a, func(s *store.Settings) { s.Accent = value })
		})
	}
	if d.rightClickClk.Clicked(gtx) {
		finishEditing()
		a.choiceMenu(rightClickChoices, a.set.RightClick, func(value string) {
			saveSettings(a, func(s *store.Settings) { s.RightClick = value })
		})
	}
	if d.bgPickClk.Clicked(gtx) {
		finishEditing()
		pickFiles(a, "选择背景图片", func(paths []string) {
			if len(paths) > 0 {
				saveSettings(a, func(s *store.Settings) { s.Background = paths[0] })
			}
		})
	}
	if d.bgClearClk.Clicked(gtx) {
		finishEditing()
		saveSettings(a, func(s *store.Settings) { s.Background = "" })
	}
}

func (d *settingsDialog) Layout(gtx layout.Context, a *App) layout.Dimensions {
	d.events(gtx, a)
	if !a.set.Animations {
		d.categoryAt = time.Time{}
	}
	progress := a.animIn(gtx, d.categoryAt, animPanel)
	opacity := 0.75 + 0.25*progress
	th := a.th
	w := max(0, min(gtx.Dp(900), gtx.Constraints.Max.X-gtx.Dp(36)))
	h := max(0, min(gtx.Dp(620), gtx.Constraints.Max.Y-gtx.Dp(48)))
	side := gtx.Dp(176)
	compact := w < gtx.Dp(440)
	switch {
	case compact:
		side = gtx.Dp(56)
	case w < gtx.Dp(650):
		side = gtx.Dp(138)
	}
	head := gtx.Dp(64)
	if w <= side || h <= head {
		return layout.Dimensions{}
	}

	size := image.Pt(w, h)
	r := image.Rectangle{Max: size}
	rad := gtx.Dp(12)
	shadow(gtx.Ops, r, rad)
	area := clip.UniformRRect(r, rad).Push(gtx.Ops)
	bg := th.Bg1
	if th.Light {
		bg = rgb(0xf9f9fb)
	}
	fill(gtx.Ops, r, bg)
	sideBG := mix(th.Bg1, th.Bg0, 0.45)
	if th.Light {
		sideBG = mix(th.Bg1, th.Bg3, 0.65)
	}
	fill(gtx.Ops, image.Rect(0, 0, side, h), sideBG)
	fill(gtx.Ops, image.Rect(side-1, 0, side, h), th.Border)
	heading := func(title string, opacity float32) layout.FlexChild {
		return layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return th.txtW(gtx, title, 18, alpha(th.Text, uint8(255*opacity)), font.SemiBold)
		})
	}
	layoutInRect(gtx, image.Rect(0, 0, side, head), func(gtx layout.Context) layout.Dimensions {
		if compact {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return drawIcon(gtx, icSettings, 20, th.Text2) })
		}
		return layout.Inset{Left: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, heading("设置", 1))
		})
	})
	layoutInRect(gtx, image.Rect(0, head, side, h), func(gtx layout.Context) layout.Dimensions {
		return d.layoutNavigation(gtx, th, compact, progress)
	})
	layoutInRect(gtx, image.Rect(side, 0, w, head), func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: 24, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				heading(settingsCategories[d.category].title, opacity),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return th.iconButton(gtx, &d.closeClk, icClose, 32, 17, th.Text2, false, "关闭")
				}),
			)
		})
	})
	fill(gtx.Ops, image.Rect(side, head-1, w, head), th.Border)
	layoutInRect(gtx, image.Rect(side, head, w, h), func(gtx layout.Context) layout.Dimensions {
		var dims layout.Dimensions
		faded(gtx, opacity, image.Pt(0, gtx.Dp(24)), func() {
			dims = d.layoutPage(gtx, a)
		})
		return dims
	})
	if gtx.Now.Before(d.notice.until) {
		cg := gtx
		cg.Constraints = layout.Exact(size)
		a.layoutToast(cg, d.notice, image.Pt(0, gtx.Dp(12)), func(size image.Point) image.Point {
			return image.Pt((w-size.X)/2, max(0, h-size.Y-gtx.Dp(32)))
		})
	}
	area.Pop()
	strokeRR(gtx.Ops, r, rad, float32(max(gtx.Dp(1), 1)), th.BorderHi)
	return layout.Dimensions{Size: size}
}

func (d *settingsDialog) layoutNavigation(gtx layout.Context, th *Theme, compact bool, progress float32) layout.Dimensions {
	return layout.Inset{Top: 6, Left: 8, Right: 8, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return th.autoHideList(gtx, &d.sidebar.list, &d.sidebar.fade, len(settingsCategories), func(gtx layout.Context, i int) layout.Dimensions {
			return layout.Inset{Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				info, clk := settingsCategories[i], &d.nav[i]
				size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(36))
				r := image.Rectangle{Max: size}
				gtx.Constraints = layout.Exact(size)
				if compact && clk.Hovered() {
					th.tip.hover(gtx, clk, info.title)
				}
				return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					category := settingsCategory(i)
					weight := d.navSelection(category, progress)
					fg := th.Text2
					if clk.Hovered() || clk.Pressed() {
						fillRR(gtx.Ops, r, gtx.Dp(7), th.Bg3)
						fg = th.Text
					}
					if weight > 0 {
						opacity := uint8(255 * weight)
						fillRR(gtx.Ops, r, gtx.Dp(7), alpha(mix(th.Bg3, th.Accent, 0.10), opacity))
						fillRR(gtx.Ops, image.Rect(gtx.Dp(2), gtx.Dp(8), gtx.Dp(5), size.Y-gtx.Dp(8)), gtx.Dp(2), alpha(th.Accent, opacity))
						fg = mix(fg, th.AccentText, weight)
					}
					semantic.LabelOp(info.title).Add(gtx.Ops)
					semantic.SelectedOp(category == d.category).Add(gtx.Ops)
					area := clip.Rect(r).Push(gtx.Ops)
					pointer.CursorPointer.Add(gtx.Ops)
					area.Pop()
					icon := func(gtx layout.Context) layout.Dimensions { return drawIcon(gtx, info.icon, 17, fg) }
					if compact {
						return layout.Center.Layout(gtx, icon)
					}
					return layout.Inset{Left: 14, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(icon), hspace(10),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return th.txtW(gtx, info.title, 14, fg, font.Medium)
							}),
						)
					})
				})
			})
		})
	})
}

func (d *settingsDialog) layoutPage(gtx layout.Context, a *App) layout.Dimensions {
	th, s := a.th, a.set
	const dropdownWidth = 168
	var sections []layout.Widget
	toggle := func(label string, b *widget.Bool) layout.Widget {
		return settingsRow(th, label, 0, func(gtx layout.Context) layout.Dimensions {
			return th.toggle(gtx, b, true)
		})
	}
	number := func(label string, field *Field) layout.Widget {
		return settingsRow(th, label, 78, d.layoutInput(a, field, func(gtx layout.Context) layout.Dimensions {
			return field.Layout(gtx, th)
		}))
	}
	fontField := func(label string, combo *fontCombo) layout.Widget {
		return settingsRow(th, label, dropdownWidth, d.layoutInput(a, &combo.Field, func(gtx layout.Context) layout.Dimensions {
			return combo.Layout(gtx, th)
		}))
	}
	choice := func(label string, clk *widget.Clickable, choices [][2]string, value string) layout.Widget {
		return settingsRow(th, label, dropdownWidth, func(gtx layout.Context) layout.Dimensions {
			return selectBox(gtx, th, clk, "", choiceLabel(choices, value))
		})
	}
	switch d.category {
	case settingsAppearance:
		bgName := "选择图片…"
		if s.Background != "" {
			bgName = baseName(s.Background)
		}
		sections = []layout.Widget{
			settingsGroup(th, "界面主题", func(gtx layout.Context) layout.Dimensions {
				return d.layoutAppearanceChoices(gtx, th, s.Appearance, accentColor(s.Accent))
			}, choice("主题颜色", &d.accentClk, accentChoices, s.Accent)),
			settingsGroup(th, "个性化",
				settingsRow(th, "背景图片", 300, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return th.button(gtx, &d.bgPickClk, bgName, nil, btnDefault)
							})
						}),
						hspace(8),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if s.Background == "" {
								gtx = gtx.Disabled()
							}
							return th.button(gtx, &d.bgClearClk, "清除", nil, btnDefault)
						}),
					)
				}),
				toggle("启用动画", &d.animations)),
		}
	case settingsGeneral:
		sections = []layout.Widget{
			settingsGroup(th, "会话与退出",
				toggle("SSH 会话正常退出时自动关闭页面", &d.closeOnExit),
				toggle("关闭多个标签页时确认", &d.confirmExit)),
			settingsGroup(th, "首页", toggle("连接按最近使用排序", &d.recentOrder)),
		}
	case settingsTerminal:
		sections = []layout.Widget{
			settingsGroup(th, "字体",
				number("字号", &d.fontSize),
				fontField("西文字体", &d.fontFamily),
				fontField("中文字体", &d.cjkFont),
				fontField("Emoji 字体", &d.emojiFont)),
			settingsGroup(th, "交互与历史",
				number("回滚行数", &d.scrollback),
				choice("终端右键", &d.rightClickClk, rightClickChoices, s.RightClick),
				toggle("启用命令栏", &d.commandBar),
				toggle("选中即复制", &d.copySel)),
		}
	case settingsFiles:
		sections = []layout.Widget{
			settingsGroup(th, "下载",
				settingsRow(th, "下载位置", 304, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, d.layoutInput(a, &d.downloadDir, func(gtx layout.Context) layout.Dimensions {
							return d.downloadDir.Layout(gtx, th)
						})),
						hspace(8),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return th.button(gtx, &d.browseClk, "浏览…", nil, btnDefault)
						}),
					)
				})),
			settingsGroup(th, "目录显示",
				toggle("文件跟随终端目录", &d.follow),
				toggle("显示隐藏文件", &d.hidden)),
		}
	case settingsMonitor:
		sections = []layout.Widget{
			settingsGroup(th, "采样", number("监控间隔（秒）", &d.interval)),
		}
	}
	page := &d.pages[d.category]
	// Keep the card margin while giving the scrollbar its own gutter.
	return layout.Inset{Left: 24, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return th.autoHideList(gtx, &page.list, &page.fade, len(sections), func(gtx layout.Context, i int) layout.Dimensions {
			return layout.Inset{Right: 16}.Layout(gtx, sections[i])
		})
	})
}

func (d *settingsDialog) layoutInput(a *App, field *Field, draw layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		dims := draw(gtx)
		for i := range d.inputs {
			input := &d.inputs[i]
			if input.field == field {
				// Observe clicks without interfering with selection or focus.
				area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
				pass := pointer.PassOp{}.Push(gtx.Ops)
				event.Op(gtx.Ops, &input.press)
				pass.Pop()
				area.Pop()
				if input.valueRange != "" && gtx.Enabled() && gtx.Focused(&field.Editor) {
					if input.rangeAt.IsZero() {
						input.rangeAt = gtx.Now
					}
					faded(gtx, a.animIn(gtx, input.rangeAt, animMenu), image.Pt(0, gtx.Dp(3)), func() {
						layoutSettingsRange(gtx, a.th, dims.Size.X, input.valueRange)
					})
				} else {
					input.rangeAt = time.Time{}
				}
				break
			}
		}
		return dims
	}
}

func layoutSettingsRange(gtx layout.Context, th *Theme, fieldWidth int, valueRange string) {
	gtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(160), gtx.Dp(40))}
	rec := op.Record(gtx.Ops)
	dims := layout.Inset{Left: 9, Right: 9, Top: 4, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return th.txt(gtx, valueRange, 12, th.Text)
	})
	call := rec.Stop()
	tail := gtx.Dp(4)
	pos := image.Pt((fieldWidth-dims.Size.X)/2, -dims.Size.Y-tail-gtx.Dp(3))
	defer op.Offset(pos).Push(gtx.Ops).Pop()
	r := image.Rectangle{Max: dims.Size}
	rad := gtx.Dp(6)
	fillRR(gtx.Ops, r, rad, th.Bg3)
	strokeRR(gtx.Ops, r, rad, float32(gtx.Dp(1)), th.BorderHi)
	x, y := float32(dims.Size.X)/2, float32(dims.Size.Y)
	var point clip.Path
	point.Begin(gtx.Ops)
	point.MoveTo(f32.Pt(x-float32(tail), y-1))
	point.LineTo(f32.Pt(x, y+float32(tail)))
	point.LineTo(f32.Pt(x+float32(tail), y-1))
	point.Close()
	paint.FillShape(gtx.Ops, th.Bg3, clip.Outline{Path: point.End()}.Op())
	call.Add(gtx.Ops)
}

func settingsGroup(th *Theme, title string, rows ...layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: 16, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return column(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return th.txtW(gtx, title, 14, th.Text, font.SemiBold)
					})
				}),
				vspace(9),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					rec := op.Record(gtx.Ops)
					d := layout.Inset{Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						children := make([]layout.FlexChild, 0, len(rows)*2-1)
						for i, row := range rows {
							if i > 0 {
								children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									h := max(gtx.Dp(1), 1)
									r := image.Rect(0, 0, gtx.Constraints.Max.X, h)
									fill(gtx.Ops, r, th.Border)
									return layout.Dimensions{Size: r.Max}
								}))
							}
							children = append(children, layout.Rigid(row))
						}
						return column(gtx, children...)
					})
					call := rec.Stop()
					r := image.Rectangle{Max: d.Size}
					fillRR(gtx.Ops, r, gtx.Dp(9), th.Bg2)
					strokeRR(gtx.Ops, r, gtx.Dp(9), float32(max(gtx.Dp(1), 1)), th.Border)
					call.Add(gtx.Ops)
					return d
				}),
			)
		})
	}
}

// settingsRow lays out a label and a control on opposite sides of a card.
func settingsRow(th *Theme, label string, width unit.Dp, control layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		w := gtx.Constraints.Max.X
		gtx.Constraints = layout.Exact(image.Pt(w, gtx.Dp(48)))
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return Label{Text: label, Size: 13, Color: th.Text, MaxLines: 2}.Layout(gtx, th)
			}),
			hspace(12),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = image.Point{}
				if width > 0 {
					gtx.Constraints.Max.X = min(gtx.Dp(width), w*2/3, gtx.Constraints.Max.X)
				}
				return control(gtx)
			}),
		)
	}
}

func (d *settingsDialog) layoutAppearanceChoices(gtx layout.Context, th *Theme, appearance string, accent color.NRGBA) layout.Dimensions {
	return layout.Inset{Top: 14, Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		w, gap := gtx.Constraints.Max.X, gtx.Dp(10)
		cols := min(len(appearanceChoices), max(1, (w+gap)/(gtx.Dp(104)+gap)))
		tileWidth := (w - (cols-1)*gap) / cols
		rows := make([]layout.FlexChild, 0, 4)
		for start := 0; start < len(appearanceChoices); start += cols {
			if start > 0 {
				rows = append(rows, vspace(10))
			}
			row := make([]layout.FlexChild, 0, 2*cols-1)
			for i := start; i < min(start+cols, len(appearanceChoices)); i++ {
				if i > start {
					row = append(row, hspace(10))
				}
				row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X, gtx.Constraints.Max.X = tileWidth, tileWidth
					return d.appearanceTile(gtx, th, i, appearance, accent)
				}))
			}
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Flex{}.Layout(gtx, row...) }))
		}
		return column(gtx, rows...)
	})
}

func (d *settingsDialog) appearanceTile(gtx layout.Context, th *Theme, i int, appearance string, accent color.NRGBA) layout.Dimensions {
	mode, label := appearanceChoices[i][0], appearanceChoices[i][1]
	clk := &d.appearanceClk[i]
	selected := appearance == mode
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.LabelOp(label).Add(gtx.Ops)
		semantic.SelectedOp(selected).Add(gtx.Ops)
		w, h := gtx.Constraints.Max.X, gtx.Dp(72)
		r := image.Rect(0, 0, w, h)
		area := clip.Rect{Max: image.Pt(w, h+gtx.Dp(29))}.Push(gtx.Ops)
		pointer.CursorPointer.Add(gtx.Ops)
		area.Pop()
		border, text := th.BorderHi, th.Text2
		stroke := float32(max(gtx.Dp(1), 1))
		switch {
		case selected:
			border, text = accent, th.AccentText
			stroke = float32(max(gtx.Dp(2), 1))
		case clk.Hovered():
			border, text = th.Text3, th.Text
		}
		settingsThemePreview(gtx, r, mode, accent)
		strokeRR(gtx.Ops, r, gtx.Dp(7), stroke, border)
		return layout.Inset{Top: 78, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return th.txtW(gtx, label, 11, text, font.Medium)
			})
		})
	})
}

// settingsThemePreview draws a miniature NLR Shell session in each palette.
func settingsThemePreview(gtx layout.Context, r image.Rectangle, mode string, accent color.NRGBA) {
	area := clip.UniformRRect(r, gtx.Dp(7)).Push(gtx.Ops)
	defer area.Pop()
	draw := func(r image.Rectangle, light, lightTerminal bool) {
		bg, side, uiLine := rgb(0x13161c), rgb(0x232932), rgb(0x627183)
		terminal, termLine := rgb(0x0b0d10), rgb(0x82909d)
		if light {
			bg, side, uiLine = rgb(0xdce1e8), rgb(0xf2f4f7), rgb(0xa2abb8)
		}
		if lightTerminal {
			terminal, termLine = rgb(0xffffff), rgb(0x8d98a6)
		}
		fill(gtx.Ops, r, bg)
		pad, toolbar := gtx.Dp(6), gtx.Dp(10)
		split := r.Dx() / 3
		fill(gtx.Ops, image.Rect(0, toolbar, split, r.Max.Y), side)
		fill(gtx.Ops, image.Rect(split+1, toolbar, r.Max.X, r.Max.Y), terminal)
		fillRR(gtx.Ops, image.Rect(pad, gtx.Dp(4), pad+gtx.Dp(10), gtx.Dp(7)), 1, accent)
		for i := range 3 {
			x := r.Max.X - pad - i*gtx.Dp(5)
			fillRR(gtx.Ops, image.Rect(x-gtx.Dp(2), gtx.Dp(4), x, gtx.Dp(6)), 1, uiLine)
		}
		for i := range 5 {
			y := toolbar + pad + i*gtx.Dp(7)
			fillRR(gtx.Ops, image.Rect(pad, y, max(pad, split-pad-i%2*gtx.Dp(5)), y+gtx.Dp(2)), 1, uiLine)
		}
		x := split + pad + 1
		for i, part := range []int{30, 80, 58, 68, 23} {
			y := toolbar + pad + i*gtx.Dp(7)
			c := termLine
			if i == 0 || i == 4 {
				c = accent
			}
			width := max(0, r.Dx()-x-pad) * part / 100
			fillRR(gtx.Ops, image.Rect(x, y, x+width, y+gtx.Dp(2)), 1, c)
		}
	}
	switch mode {
	case store.AppearanceSystem:
		half := r.Dx() / 2
		draw(image.Rect(0, 0, half, r.Dy()), true, false)
		side := op.Offset(image.Pt(half, 0)).Push(gtx.Ops)
		draw(image.Rect(0, 0, r.Dx()-half, r.Dy()), false, false)
		side.Pop()
	case store.AppearanceLight:
		draw(r, true, false)
	case store.AppearanceLightTerm:
		draw(r, true, true)
	default:
		draw(r, false, false)
	}
}
