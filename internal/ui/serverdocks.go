package ui

import (
	"image"
	"math"
	"slices"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"nlrshell/internal/store"
)

var serverPanelLabels = map[store.ServerPanelID]string{
	store.PanelServer:    "服务器信息",
	store.PanelCPU:       "CPU",
	store.PanelMemory:    "内存",
	store.PanelNetwork:   "网络",
	store.PanelDisks:     "磁盘",
	store.PanelProcesses: "进程",
	store.PanelFiles:     "文件列表",
	store.PanelTasks:     "传输任务",
}

func (a *App) serverPanelVisible(id store.ServerPanelID) bool {
	for _, p := range a.set.ServerPanels {
		if p.ID == id {
			return !p.Hidden
		}
	}
	return false
}

func (a *App) monitorPanelsVisible() bool {
	return slices.ContainsFunc(a.set.ServerPanels, func(p store.ServerPanel) bool {
		return p.ID.IsMonitor() && !p.Hidden
	})
}

func (a *App) showServerPanels(id store.ServerPanelID, show bool) {
	panels := slices.Clone(a.set.ServerPanels)
	for i, p := range panels {
		if p.ID == id || (id == "" && p.ID.IsMonitor()) {
			panels[i].Hidden = !show
		}
	}
	if !slices.Equal(panels, a.set.ServerPanels) {
		a.updateSettings(func(s *store.Settings) { s.ServerPanels = panels })
	}
}

func (a *App) serverPanelMenu() {
	edit := "编辑布局"
	if a.panelEditing {
		edit = "完成布局编辑"
	}
	items := []MenuItem{
		{Label: edit, Icon: icGrip, Do: func() { a.panelEditing = !a.panelEditing }},
		{Sep: true},
	}
	for _, p := range store.DefaultServerPanels() {
		items = append(items, MenuItem{
			Label: serverPanelLabels[p.ID], Checked: a.serverPanelVisible(p.ID),
			Do: func() { a.showServerPanels(p.ID, !a.serverPanelVisible(p.ID)) },
		})
	}
	items = append(items, MenuItem{Sep: true}, MenuItem{Label: "恢复默认布局", Icon: icReplay, Do: func() {
		def := store.DefaultSettings()
		a.updateSettings(func(s *store.Settings) {
			s.ServerPanels = store.DefaultServerPanels()
			s.SidebarWidth, s.RightDockWidth = def.SidebarWidth, def.RightDockWidth
			s.FilesHeight, s.TopDockHeight = def.FilesHeight, def.TopDockHeight
		})
	}})
	a.Menu(items...)
}

type dockList struct {
	list widget.List
	fade listFade
}

type serverDocks struct {
	regions     [4]dockList
	splits      [4]Splitter
	panelSplits map[[2]store.ServerPanelID]*Splitter
	panels      map[store.ServerPanelID]*dockList // scrolling within top/bottom monitor tiles
	dockGeometry
	drag serverPanelDrag
}

type dockGeometry struct {
	areas    [4]image.Rectangle
	terminal image.Rectangle
	hits     []serverPanelHit
}

type serverPanelHit struct {
	id     store.ServerPanelID
	dock   store.PanelDock
	bounds image.Rectangle
	rect   image.Rectangle
	head   image.Rectangle
}

type serverPanelDrag struct {
	source     serverPanelHit
	origin     dockGeometry
	positions  [4]layout.Position
	drop       panelDrop
	hasDrop    bool
	pointerID  pointer.ID
	start, pos image.Point
	moving     bool
}

type panelDrop struct {
	dock   store.PanelDock
	anchor store.ServerPanelID
	after  bool
}

const (
	panelGripHeight = unit.Dp(26)
	minPanelWidth   = unit.Dp(208)
)

func (d *serverDocks) layout(gtx layout.Context, sv *sessionView, terminal layout.Widget) layout.Dimensions {
	a := sv.a
	size := gtx.Constraints.Max
	d.pointerEvents(gtx, a)
	d.hits = d.hits[:0]

	panels := a.set.ServerPanels
	var ghost store.ServerPanelID
	drag := &d.drag
	if drag.moving {
		id := drag.source.id
		drop, ok := drag.target(gtx, drag.pos)
		if drop != drag.drop || ok != drag.hasDrop {
			d.restoreDockScroll()
			drag.drop, drag.hasDrop = drop, ok
		}
		if ok {
			panels = moveServerPanel(panels, id, drop)
			ghost = id
		} else {
			panels = slices.DeleteFunc(slices.Clone(panels), func(p store.ServerPanel) bool { return p.ID == id })
		}
	}
	var docks [4][]store.ServerPanel
	for _, p := range panels {
		if !p.Hidden {
			docks[p.Dock] = append(docks[p.Dock], p)
		}
	}
	prefs := [4]*int{&a.set.SidebarWidth, &a.set.RightDockWidth, &a.set.TopDockHeight, &a.set.FilesHeight}
	split := gtx.Dp(splitterWidth)
	width, maxWidth := dockExtents(gtx, size.X, gtx.Dp(360), split, docks[:2], prefs[:2])
	height, maxHeight := dockExtents(gtx, size.Y, gtx.Dp(140), split, docks[2:], prefs[2:])
	center := image.Rect(width[0], 0, size.X-width[1], size.Y)
	d.terminal = image.Rect(center.Min.X, height[0], center.Max.X, size.Y-height[1])
	d.areas = [4]image.Rectangle{
		image.Rect(0, 0, width[0]-split, size.Y),
		image.Rect(size.X-width[1]+split, 0, size.X, size.Y),
		image.Rect(center.Min.X, 0, center.Max.X, height[0]-split),
		image.Rect(center.Min.X, size.Y-height[1]+split, center.Max.X, size.Y),
	}
	dividers := [4]image.Rectangle{
		image.Rect(width[0]-split, 0, width[0], size.Y),
		image.Rect(size.X-width[1], 0, size.X-width[1]+split, size.Y),
		image.Rect(center.Min.X, height[0]-split, center.Max.X, height[0]),
		image.Rect(center.Min.X, size.Y-height[1], center.Max.X, size.Y-height[1]+split),
	}
	extents := [4]int{width[0], width[1], height[0], height[1]}
	for i, ids := range docks {
		if len(ids) == 0 || extents[i] <= split {
			d.areas[i] = image.Rectangle{}
			continue
		}
		dock := store.PanelDock(i)
		axis, lo, hi := layout.Horizontal, 200, maxWidth
		if dock >= store.DockTop {
			axis, lo, hi = layout.Vertical, 120, maxHeight
		}
		grow := 1
		if dock == store.DockRight || dock == store.DockBottom {
			grow = -1
		}
		pref := prefs[i]
		value := min(*pref, hi)
		before := value
		layoutInRect(gtx, dividers[i], func(gtx layout.Context) layout.Dimensions {
			return d.splits[i].Layout(gtx, a.th, axis, &value, min(lo, hi), hi, grow, dividers[i].Min)
		})
		if value != before {
			a.updateSettings(func(*store.Settings) { *pref = value })
			gtx.Execute(op.InvalidateCmd{})
		}
	}

	layoutInRect(gtx, d.terminal, terminal)
	bodies := sv.mon.panels(gtx)
	bodies[store.PanelFiles] = sv.files.Layout
	bodies[store.PanelTasks] = sv.tasks.Layout
	for i, ids := range docks {
		if !d.areas[i].Empty() {
			d.layoutRegion(gtx, a, store.PanelDock(i), ids, bodies, ghost)
		}
	}
	d.layoutDrag(gtx, a, bodies)
	return layout.Dimensions{Size: size}
}

func dockExtents(gtx layout.Context, span, reserve, split int, docks [][]store.ServerPanel, prefs []*int) ([2]int, int) {
	var sizes [2]int
	count := 0
	for _, ids := range docks {
		if len(ids) > 0 {
			count++
		}
	}
	if count == 0 {
		return sizes, 0
	}
	limit := max(0, (span-min(reserve, span/2))/count-split)
	hi := int(float32(limit) / gtx.Metric.PxPerDp)
	for i, ids := range docks {
		if len(ids) > 0 && limit > 0 {
			sizes[i] = min(gtx.Dp(unit.Dp(*prefs[i])), limit) + split
		}
	}
	return sizes, hi
}

func layoutInRect(gtx layout.Context, r image.Rectangle, body layout.Widget) layout.Dimensions {
	if r.Empty() {
		return layout.Dimensions{}
	}
	offset := op.Offset(r.Min).Push(gtx.Ops)
	defer offset.Pop()
	defer clip.Rect{Max: r.Size()}.Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(r.Size())
	return body(gtx)
}

func panelWidthShare(p store.ServerPanel) float64 {
	if p.WidthShare > 0 && !math.IsInf(p.WidthShare, 0) {
		return min(p.WidthShare, 1e6)
	}
	return 1
}

func horizontalPanelWidths(span, minimum, split int, panels []store.ServerPanel) []int {
	widths := make([]int, len(panels))
	if len(panels) == 1 {
		widths[0] = span
		return widths
	}
	// Reserve a readable minimum for every panel, then divide the remaining
	// space by the saved shares. Narrow docks retain their horizontal scroll.
	extra := max(0, span-split*(len(panels)-1)-minimum*len(panels))
	total := 0.0
	for _, panel := range panels {
		total += panelWidthShare(panel)
	}
	assigned, share := 0, 0.0
	for i, panel := range panels {
		share += panelWidthShare(panel)
		end := int(math.Round(float64(extra) * (share / total)))
		widths[i] = minimum + end - assigned
		assigned = end
	}
	return widths
}

func (d *serverDocks) layoutPanelSplit(gtx layout.Context, a *App, r image.Rectangle, left, right store.ServerPanel, leftWidth, rightWidth int) {
	minimum := gtx.Dp(minPanelWidth)
	extra := leftWidth + rightWidth - 2*minimum
	if extra <= 0 || d.drag.moving {
		x := r.Min.X + r.Dx()/2
		fill(gtx.Ops, image.Rect(x, r.Min.Y, x+gtx.Dp(1), r.Max.Y), a.th.Border)
		return
	}
	if d.panelSplits == nil {
		d.panelSplits = make(map[[2]store.ServerPanelID]*Splitter)
	}
	pair := [2]store.ServerPanelID{left.ID, right.ID}
	splitter := d.panelSplits[pair]
	if splitter == nil {
		splitter = new(Splitter)
		d.panelSplits[pair] = splitter
	}
	before := int(math.Round(float64(gtx.Metric.PxToDp(leftWidth))))
	value := before
	lo, hi := int(minPanelWidth), int(math.Round(float64(gtx.Metric.PxToDp(minimum+extra))))
	layoutInRect(gtx, r, func(gtx layout.Context) layout.Dimensions {
		return splitter.Layout(gtx, a.th, layout.Horizontal, &value, lo, hi, 1, r.Min)
	})
	if value == before {
		return
	}
	// Redistribute only the two neighboring panels' shares.
	total := panelWidthShare(left) + panelWidthShare(right)
	fraction := float64(gtx.Dp(unit.Dp(value))-minimum) / float64(extra)
	fraction = min(max(fraction, 0.000001), 0.999999)
	panels := slices.Clone(a.set.ServerPanels)
	for i, p := range panels {
		switch p.ID {
		case left.ID:
			panels[i].WidthShare = total * fraction
		case right.ID:
			panels[i].WidthShare = total * (1 - fraction)
		}
	}
	a.updateSettings(func(s *store.Settings) { s.ServerPanels = panels })
	gtx.Execute(op.InvalidateCmd{})
}

func (d *serverDocks) layoutRegion(gtx layout.Context, a *App, dock store.PanelDock, panels []store.ServerPanel, bodies map[store.ServerPanelID]layout.Widget, ghost store.ServerPanelID) {
	r := d.areas[dock]
	horizontal := dock >= store.DockTop
	th := a.th
	region := &d.regions[dock]
	split := gtx.Dp(splitterWidth)
	var widths, heights []int
	if horizontal {
		widths = horizontalPanelWidths(r.Dx(), gtx.Dp(minPanelWidth), split, panels)
	} else {
		heights = make([]int, len(panels))
	}
	grip := 0
	if a.panelEditing {
		grip = gtx.Dp(panelGripHeight)
	}
	layoutInRect(gtx, r, func(gtx layout.Context) layout.Dimensions {
		fill(gtx.Ops, image.Rectangle{Max: r.Size()}, th.Bg1)
		el := func(gtx layout.Context, i int) layout.Dimensions {
			id := panels[i].ID
			width, height := r.Dx(), r.Dy()
			if horizontal {
				width = widths[i]
			} else if !id.IsMonitor() && len(panels) > 1 {
				height = min(height, max(gtx.Dp(200), height*2/3))
			}
			gtx.Constraints = layout.Exact(image.Pt(width, height))
			if id == ghost {
				// Measure a vertical monitor panel at its destination width.
				// Other panels fill a tile whose size is already known.
				if !horizontal && id.IsMonitor() {
					rec := op.Record(gtx.Ops)
					height = d.layoutPanel(gtx.Disabled(), th, dock, id, grip, bodies[id]).Size.Y
					rec.Stop()
				}
				panelDropPreview(gtx, th, id, image.Pt(width, height))
			} else {
				height = d.layoutPanel(gtx, th, dock, id, grip, bodies[id]).Size.Y
			}
			if horizontal {
				if i+1 < len(panels) {
					width += split
				}
			} else {
				heights[i] = height
				if i+1 < len(panels) {
					fill(gtx.Ops, image.Rect(0, height-1, width, height), th.Border)
				}
			}
			return layout.Dimensions{Size: image.Pt(width, height)}
		}
		if region.list.Position.First >= len(panels) {
			region.list.Position = layout.Position{}
		}
		if !horizontal {
			return th.autoHideList(gtx, &region.list, &region.fade, len(panels), el)
		}
		region.list.Axis = layout.Horizontal
		list := material.List(th.Mat, &region.list)
		list.AnchorStrategy = material.Overlay
		list.Indicator.Color = alpha(th.Text3, 0x88)
		list.Indicator.HoverColor = th.Text2
		list.Indicator.MinorWidth = 6
		return list.Layout(gtx, len(panels), el)
	})

	if !horizontal && !a.panelEditing {
		return
	}
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	pos := region.list.Position
	offset := -pos.Offset
	ghostVisible := false
	for i := pos.First; i < min(pos.First+pos.Count, len(panels)); i++ {
		panel := r
		if horizontal {
			panel.Min.X += offset
			panel.Max.X = panel.Min.X + widths[i]
			offset += widths[i] + split
			if i+1 < len(panels) && panel.Max.X < r.Max.X {
				divider := image.Rect(panel.Max.X, r.Min.Y, panel.Max.X+split, r.Max.Y)
				d.layoutPanelSplit(gtx, a, divider, panels[i], panels[i+1], widths[i], widths[i+1])
			}
		} else {
			panel.Min.Y += offset
			panel.Max.Y = panel.Min.Y + heights[i]
			offset += heights[i]
		}
		if !a.panelEditing {
			continue
		}
		head := panel
		head.Max.Y = min(head.Max.Y, head.Min.Y+grip)
		visible := panel.Intersect(r)
		d.hits = append(d.hits, serverPanelHit{id: panels[i].ID, dock: dock, bounds: panel, rect: visible, head: head.Intersect(r)})
		if panels[i].ID == ghost && !visible.Empty() {
			ghostVisible = true
		}
	}
	// An insertion after a partially visible tile may start off-screen.
	if i := slices.IndexFunc(panels, func(p store.ServerPanel) bool { return p.ID == ghost }); i >= 0 && !ghostVisible {
		region.list.ScrollTo(i)
		gtx.Execute(op.InvalidateCmd{})
	}
}

func (d *serverDocks) layoutPanel(gtx layout.Context, th *Theme, dock store.PanelDock, id store.ServerPanelID, grip int, body layout.Widget) layout.Dimensions {
	size := gtx.Constraints.Max
	grip = min(grip, size.Y)
	if grip > 0 {
		d.panelGrip(gtx, th, id, image.Pt(size.X, grip))
	}
	shift := op.Offset(image.Pt(0, grip)).Push(gtx.Ops)
	defer shift.Pop()
	gtx.Constraints = layout.Exact(image.Pt(size.X, size.Y-grip))
	if !id.IsMonitor() {
		body(gtx)
	} else if dock >= store.DockTop {
		if d.panels == nil {
			d.panels = make(map[store.ServerPanelID]*dockList)
		}
		if d.panels[id] == nil {
			d.panels[id] = new(dockList)
		}
		p := d.panels[id]
		th.autoHideList(gtx, &p.list, &p.fade, 1, func(gtx layout.Context, _ int) layout.Dimensions { return body(gtx) })
	} else {
		gtx.Constraints.Min.Y = 0
		size.Y = body(gtx).Size.Y + grip + gtx.Dp(5)
	}
	return layout.Dimensions{Size: size}
}

func panelDropPreview(gtx layout.Context, th *Theme, id store.ServerPanelID, size image.Point) {
	r := image.Rectangle{Max: size}.Inset(gtx.Dp(4))
	if r.Empty() {
		return
	}
	rad := gtx.Dp(6)
	fillRR(gtx.Ops, r, rad, mix(th.Bg1, th.Accent, 0.15))
	strokeRR(gtx.Ops, r, rad, float32(max(gtx.Dp(1), 1)), th.Accent)
	layoutInRect(gtx, r, func(gtx layout.Context) layout.Dimensions {
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return th.txtW(gtx, serverPanelLabels[id], 12, th.AccentText, font.SemiBold)
		})
	})
}

func (d *serverDocks) panelGrip(gtx layout.Context, th *Theme, id store.ServerPanelID, size image.Point) {
	r := image.Rectangle{Max: size}
	fill(gtx.Ops, r, th.Bg2)
	fill(gtx.Ops, image.Rect(0, size.Y-1, size.X, size.Y), th.Border)
	c := th.Text2
	if d.drag.source.id == id {
		fill(gtx.Ops, r, alpha(th.Accent, 0x24))
		c = th.AccentText
	}
	layoutInRect(gtx, r, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: 10, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return drawIcon(gtx, icGrip, 14, c) }),
				hspace(7),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return th.txtW(gtx, serverPanelLabels[id], 11, c, font.SemiBold)
				}),
			)
		})
	})
}

func (d *serverDocks) pointerEvents(gtx layout.Context, a *App) {
	if !a.panelEditing || !gtx.Enabled() {
		d.endDrag(false)
		return
	}
	drag := &d.drag
	for {
		e, ok := gtx.Event(pointer.Filter{Target: drag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			return
		}
		p := e.(pointer.Event)
		at := image.Pt(int(p.Position.X), int(p.Position.Y))
		switch p.Kind {
		case pointer.Press:
			if drag.source.id == "" && (p.Source == pointer.Touch || p.Buttons.Contain(pointer.ButtonPrimary)) {
				for _, hit := range d.hits {
					if at.In(hit.head) {
						*drag = serverPanelDrag{source: hit, origin: d.dockGeometry, pointerID: p.PointerID, start: at, pos: at}
						drag.origin.hits = slices.Clone(d.hits)
						for i := range d.regions {
							drag.positions[i] = d.regions[i].list.Position
						}
						break
					}
				}
			}
		case pointer.Drag:
			if drag.source.id != "" && drag.pointerID == p.PointerID {
				drag.pos = at
				if !drag.moving && abs(at.X-drag.start.X)+abs(at.Y-drag.start.Y) >= gtx.Dp(5) {
					drag.moving = true
					gtx.Execute(pointer.GrabCmd{Tag: drag, ID: p.PointerID})
				}
			}
		case pointer.Release:
			if drag.source.id != "" && drag.pointerID == p.PointerID {
				accepted := false
				if drag.moving {
					if drop, ok := drag.target(gtx, at); ok {
						panels := moveServerPanel(a.set.ServerPanels, drag.source.id, drop)
						if !slices.Equal(a.set.ServerPanels, panels) {
							a.updateSettings(func(s *store.Settings) { s.ServerPanels = panels })
							accepted = true
						}
					}
				}
				d.endDrag(accepted)
			}
		case pointer.Cancel:
			d.endDrag(false)
		}
	}
}

func (d *serverDocks) endDrag(accepted bool) {
	if d.drag.moving && !accepted {
		d.restoreDockScroll()
	}
	d.drag = serverPanelDrag{}
}

func (d *serverDocks) restoreDockScroll() {
	for i := range d.regions {
		d.regions[i].list.Position = d.drag.positions[i]
	}
}

func moveServerPanel(panels []store.ServerPanel, id store.ServerPanelID, drop panelDrop) []store.ServerPanel {
	find := func(panels []store.ServerPanel, id store.ServerPanelID) int {
		return slices.IndexFunc(panels, func(p store.ServerPanel) bool { return p.ID == id })
	}
	i := find(panels, id)
	if i < 0 || drop.anchor == id {
		return panels
	}
	panel := panels[i]
	panel.Dock = drop.dock
	out := slices.Delete(slices.Clone(panels), i, i+1)
	at := len(out)
	if j := find(out, drop.anchor); j >= 0 {
		at = j
		if drop.after {
			at++
		}
	}
	return slices.Insert(out, at, panel)
}

func (drag *serverPanelDrag) target(gtx layout.Context, at image.Point) (panelDrop, bool) {
	// Base insertion targets on the layout with the floating panel's gap
	// closed so a tall panel does not delay the next target below it.
	source := drag.source
	for _, hit := range drag.origin.hits {
		if hit.id == source.id {
			continue
		}
		r := hit.rect
		if hit.dock == source.dock {
			var offset image.Point
			if hit.dock >= store.DockTop && hit.bounds.Min.X > source.bounds.Min.X {
				offset.X = source.bounds.Dx() + gtx.Dp(splitterWidth)
			} else if hit.dock < store.DockTop && hit.bounds.Min.Y > source.bounds.Min.Y {
				offset.Y = source.bounds.Dy()
			}
			r = hit.bounds.Sub(offset).Intersect(drag.origin.areas[hit.dock])
		}
		if !at.In(r) {
			continue
		}
		mid := r.Min.Add(r.Size().Div(2))
		after := at.Y >= mid.Y
		if hit.dock >= store.DockTop {
			after = at.X >= mid.X
		}
		return panelDrop{dock: hit.dock, anchor: hit.id, after: after}, true
	}
	if at.In(source.rect) {
		return panelDrop{}, false
	}
	for i, r := range drag.origin.areas {
		if at.In(r) {
			return panelDrop{dock: store.PanelDock(i)}, true
		}
	}
	r := drag.origin.terminal
	if !at.In(r) {
		return panelDrop{}, false
	}
	x, y := min(gtx.Dp(112), r.Dx()/4), min(gtx.Dp(96), r.Dy()/3)
	distances := [4]int{at.X - r.Min.X, r.Max.X - 1 - at.X, at.Y - r.Min.Y, r.Max.Y - 1 - at.Y}
	limits := [4]int{x, x, y, y}
	nearest := -1
	for i, distance := range distances {
		if drag.origin.areas[i].Empty() && distance < limits[i] && (nearest < 0 || distance < distances[nearest]) {
			nearest = i
		}
	}
	if nearest >= 0 {
		return panelDrop{dock: store.PanelDock(nearest)}, true
	}
	return panelDrop{}, false
}

func (d *serverDocks) layoutDrag(gtx layout.Context, a *App, bodies map[store.ServerPanelID]layout.Widget) {
	if !a.panelEditing || !gtx.Enabled() {
		return
	}
	drag := &d.drag
	if !drag.moving {
		for _, hit := range d.hits {
			if !hit.head.Empty() {
				area := clip.Rect(hit.head).Push(gtx.Ops)
				event.Op(gtx.Ops, drag)
				pointer.CursorGrab.Add(gtx.Ops)
				area.Pop()
			}
		}
		return
	}
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, drag)
	pointer.CursorGrabbing.Add(gtx.Ops)

	th := a.th
	r := drag.floatingRect()
	rad := gtx.Dp(8)
	shadow(gtx.Ops, r, rad)
	faded(gtx, 0.90, image.Point{}, func() {
		offset := op.Offset(r.Min).Push(gtx.Ops)
		defer offset.Pop()
		r := image.Rectangle{Max: r.Size()}
		area := clip.UniformRRect(r, rad).Push(gtx.Ops)
		fill(gtx.Ops, r, th.Bg1)
		cg := gtx.Disabled()
		cg.Constraints = layout.Exact(r.Size())
		// Keep the live content with the grip at the original grab offset.
		d.layoutPanel(cg, th, drag.source.dock, drag.source.id, gtx.Dp(panelGripHeight), bodies[drag.source.id])
		area.Pop()
		strokeRR(gtx.Ops, r, rad, float32(max(gtx.Dp(1), 1)), th.Accent)
	})
}

func (drag *serverPanelDrag) floatingRect() image.Rectangle {
	r := drag.source.bounds
	r.Max.Y = min(r.Max.Y, r.Min.Y+drag.origin.areas[drag.source.dock].Dy())
	return r.Add(drag.pos.Sub(drag.start))
}
