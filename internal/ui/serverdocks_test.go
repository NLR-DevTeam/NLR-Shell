package ui

import (
	"image"
	"slices"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"nlrshell/internal/store"
)

type dockTestHost struct{}

func (dockTestHost) Invalidate()                  {}
func (dockTestHost) Perform(system.Action)        {}
func (dockTestHost) SetWindowMode(app.WindowMode) {}
func (dockTestHost) HWND() uintptr                { return 0 }

func TestServerDockInteraction(t *testing.T) {
	dir := t.TempDir()
	st := store.Open(dir)
	st.UpdateSettings(func(s *store.Settings) { s.Animations = false })
	a := New(dockTestHost{}, st)
	t.Cleanup(a.Shutdown)
	sv := newSessionView(a, store.Profile{Name: "server", Host: "example.test", Port: 22})
	a.addTab(sv)

	size := image.Pt(1280, 800)
	var router input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		a.Layout(layout.Context{
			Ops: &ops, Now: time.Now(), Source: router.Source(),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(size),
		})
		router.Frame(&ops)
	}
	queue := func(kind pointer.Kind, buttons pointer.Buttons, at image.Point) {
		router.Queue(pointer.Event{
			Kind: kind, Source: pointer.Mouse, Buttons: buttons,
			Position: f32.Pt(float32(at.X), float32(at.Y)),
		})
	}
	event := func(kind pointer.Kind, buttons pointer.Buttons, at image.Point) {
		queue(kind, buttons, at)
		frame()
	}
	click := func(at image.Point) {
		event(pointer.Move, 0, at)
		event(pointer.Press, pointer.ButtonPrimary, at)
		event(pointer.Release, 0, at)
		frame()
	}
	hit := func(id store.ServerPanelID) serverPanelHit {
		t.Helper()
		for _, h := range sv.docks.hits {
			if h.id == id && !h.head.Empty() {
				return h
			}
		}
		t.Fatalf("no grip for %s", id)
		return serverPanelHit{}
	}
	startDrag := func(id store.ServerPanelID) {
		header := hit(id).head
		from := header.Min.Add(image.Pt(header.Dx()/2, header.Dy()/2+int(titleH)))
		event(pointer.Move, 0, from)
		event(pointer.Press, pointer.ButtonPrimary, from)
	}
	moveDrag := func(to image.Point) {
		event(pointer.Move, pointer.ButtonPrimary, to.Add(image.Pt(0, int(titleH))))
	}
	drop := func(to image.Point) {
		event(pointer.Release, 0, to.Add(image.Pt(0, int(titleH))))
		frame()
	}
	drag := func(id store.ServerPanelID, to image.Point) {
		startDrag(id)
		moveDrag(to)
		drop(to)
	}
	frame()

	dockButton := image.Pt(1020, 20)
	click(dockButton)
	if a.menu == nil {
		t.Fatal("panel menu did not open")
	}
	// CPU is the second visibility item, below the edit action and divider.
	click(dockButton.Add(image.Pt(30, 89)))
	if a.serverPanelVisible(store.PanelCPU) {
		t.Fatal("CPU was not hidden")
	}
	click(dockButton)
	click(dockButton.Add(image.Pt(30, 89)))
	if !a.serverPanelVisible(store.PanelCPU) {
		t.Fatal("CPU was not restored")
	}
	click(dockButton)
	click(dockButton.Add(image.Pt(30, 20)))
	if !a.panelEditing {
		t.Fatal("layout editing did not start")
	}

	original := slices.Clone(a.set.ServerPanels)
	server := hit(store.PanelServer).rect
	cpu := hit(store.PanelCPU).bounds
	center := sv.docks.terminal.Min.Add(sv.docks.terminal.Size().Div(2))
	startDrag(store.PanelServer)
	// The pointer has passed the CPU's compacted midpoint while still
	// inside the server panel's original rectangle.
	early := image.Pt(100, cpu.Min.Y-server.Dy()+cpu.Dy()/2+2)
	if !early.In(server) {
		t.Fatalf("early insertion test missed the original panel: %v", early)
	}
	moveDrag(early)
	if hit(store.PanelServer).rect.Min.Y <= hit(store.PanelCPU).rect.Min.Y {
		t.Fatal("the server panel did not move after CPU until leaving its old slot")
	}
	moveDrag(center)
	drop(center)
	startDrag(store.PanelCPU)
	moveDrag(center)
	if drag := &sv.docks.drag; !drag.moving || drag.floatingRect() != cpu.Add(center.Sub(drag.start)) {
		t.Fatalf("floating panel did not follow the grab offset: %+v", drag)
	}
	if slices.ContainsFunc(sv.docks.hits, func(h serverPanelHit) bool { return h.id == store.PanelCPU }) {
		t.Fatal("the floating panel should have no dock preview in the middle of the terminal")
	}
	beforeServer := image.Pt(100, 2)
	moveDrag(beforeServer)
	if got := hit(store.PanelServer).rect.Min.Y; got <= server.Min.Y {
		t.Fatalf("reorder preview did not make room above the server: y=%d", got)
	}
	if hit(store.PanelCPU).rect.Min.Y != server.Min.Y || !slices.Equal(a.set.ServerPanels, original) {
		t.Fatal("reorder preview is misplaced or was already saved")
	}
	drop(beforeServer)
	if a.set.ServerPanels[0].ID != store.PanelCPU {
		t.Fatalf("CPU was not reordered: %v", a.set.ServerPanels)
	}
	original = slices.Clone(a.set.ServerPanels)
	cols, rows := sv.term.cols, sv.term.rows
	startDrag(store.PanelFiles)
	moveDrag(image.Pt(size.X-140, 200))
	if !sv.docks.areas[store.DockRight].Empty() {
		t.Fatal("right dock preview appeared before the drag approached the edge")
	}
	right := image.Pt(size.X-90, 200)
	moveDrag(right)
	if files := hit(store.PanelFiles); files.dock != store.DockRight || files.rect != sv.docks.areas[store.DockRight] {
		t.Fatalf("edge preview did not show the destination panel: %+v", files)
	}
	if sv.term.cols != cols || sv.term.rows != rows || !slices.Equal(a.set.ServerPanels, original) {
		t.Fatal("edge preview resized the terminal grid or saved the layout")
	}
	moveDrag(center)
	drop(center)
	if !slices.Equal(a.set.ServerPanels, original) || hit(store.PanelFiles).dock != store.DockBottom {
		t.Fatal("dropping away from the edges changed the panel layout")
	}
	drag(store.PanelFiles, right)
	if got := hit(store.PanelFiles).dock; got != store.DockRight {
		t.Fatalf("files dock = %v, want right", got)
	}
	terminal := sv.docks.terminal
	drag(store.PanelFiles, image.Pt(terminal.Min.X+terminal.Dx()/2, terminal.Min.Y+70))
	if got := hit(store.PanelFiles).dock; got != store.DockTop {
		t.Fatalf("files dock = %v, want top", got)
	}
	top := hit(store.PanelFiles).rect
	drag(store.PanelCPU, image.Pt(top.Max.X-20, top.Min.Y+20))
	if cpu, files := hit(store.PanelCPU), hit(store.PanelFiles); cpu.dock != store.DockTop || cpu.rect.Min.X <= files.rect.Min.X {
		t.Fatalf("CPU did not dock beside files: CPU %+v, files %+v", cpu, files)
	}

	click(dockButton)
	click(dockButton.Add(image.Pt(30, 269)))
	if got := hit(store.PanelTasks).dock; got != store.DockRight {
		t.Fatalf("transfers dock = %v, want right", got)
	}
	click(dockButton)
	click(dockButton.Add(image.Pt(30, 239)))
	if a.serverPanelVisible(store.PanelFiles) || !a.serverPanelVisible(store.PanelTasks) {
		t.Fatal("hiding files also affected the transfer panel")
	}
	terminal = sv.docks.terminal
	drag(store.PanelTasks, image.Pt(terminal.Min.X+terminal.Dx()/2, terminal.Max.Y-70))
	if got := hit(store.PanelTasks).dock; got != store.DockBottom {
		t.Fatalf("transfers dock = %v, want bottom", got)
	}
	a.Flush()
	if got := store.Open(dir).Settings().ServerPanels; !slices.Equal(got, a.set.ServerPanels) {
		t.Fatalf("layout was not persisted: %v", got)
	}

	click(dockButton)
	click(dockButton.Add(image.Pt(30, 308)))
	if !slices.Equal(a.set.ServerPanels, store.DefaultServerPanels()) {
		t.Fatalf("layout did not reset: %v", a.set.ServerPanels)
	}

	// The lower tile is only partly visible, so inserting after it needs to
	// scroll the preview into view. Leaving that target restores the scroll.
	a.updateSettings(func(s *store.Settings) {
		s.ServerPanels = []store.ServerPanel{
			{ID: store.PanelFiles, Dock: store.DockLeft},
			{ID: store.PanelTasks, Dock: store.DockLeft},
			{ID: store.PanelCPU, Dock: store.DockRight},
		}
	})
	frame()
	tasks := hit(store.PanelTasks)
	startDrag(store.PanelCPU)
	moveDrag(image.Pt(tasks.rect.Min.X+20, tasks.rect.Max.Y-20))
	frame()
	if cpu := hit(store.PanelCPU); cpu.dock != store.DockLeft || cpu.rect.Empty() {
		t.Fatalf("insertion after a clipped panel was not scrolled into view: %+v", cpu)
	}
	moveDrag(center)
	drop(center)
	if got := hit(store.PanelTasks).rect; got != tasks.rect {
		t.Fatalf("canceling the preview moved the panel: got %v, want %v", got, tasks.rect)
	}

	a.updateSettings(func(s *store.Settings) {
		s.ServerPanels = []store.ServerPanel{
			{ID: store.PanelFiles, Dock: store.DockBottom},
			{ID: store.PanelTasks, Dock: store.DockBottom},
			{ID: store.PanelCPU, Dock: store.DockBottom},
		}
		for _, p := range store.DefaultServerPanels() {
			if p.ID != store.PanelFiles && p.ID != store.PanelTasks && p.ID != store.PanelCPU {
				p.Hidden = true
				s.ServerPanels = append(s.ServerPanels, p)
			}
		}
	})
	frame()
	files := hit(store.PanelFiles).bounds
	tasks = hit(store.PanelTasks)
	cpu = hit(store.PanelCPU).bounds
	seam := image.Pt((files.Max.X+tasks.bounds.Min.X)/2, files.Min.Y+int(titleH)+100)
	a.panelEditing = false
	frame()
	event(pointer.Move, 0, seam)
	event(pointer.Press, pointer.ButtonPrimary, seam)
	to := seam.Add(image.Pt(130, 0))
	event(pointer.Move, pointer.ButtonPrimary, to)
	event(pointer.Release, 0, to)
	a.panelEditing = true
	frame()
	if got := hit(store.PanelFiles).bounds.Dx(); got != files.Dx()+130 {
		t.Fatalf("dragged divider gave files width %d, want %d", got, files.Dx()+130)
	}
	if got := hit(store.PanelTasks).bounds.Dx(); got != tasks.bounds.Dx()-130 {
		t.Fatalf("dragged divider gave transfers width %d, want %d", got, tasks.bounds.Dx()-130)
	}
	if got := hit(store.PanelCPU).bounds; got != cpu {
		t.Fatalf("dragging the divider moved an unrelated panel: got %v, want %v", got, cpu)
	}
	// Keep the last movement even when it arrives in the release frame.
	seam = image.Pt(hit(store.PanelFiles).bounds.Max.X+2, files.Min.Y+int(titleH)+13)
	event(pointer.Move, 0, seam)
	event(pointer.Press, pointer.ButtonPrimary, seam)
	to = seam.Add(image.Pt(-245, 0))
	queue(pointer.Move, pointer.ButtonPrimary, to)
	queue(pointer.Release, 0, to)
	frame()
	frame()
	if got := hit(store.PanelFiles).bounds.Dx(); got != files.Dx()-115 {
		t.Fatalf("release frame gave files width %d, want %d", got, files.Dx()-115)
	}
	oldHeight := a.set.FilesHeight
	seam = image.Pt(100, sv.docks.terminal.Max.Y+2+int(titleH))
	event(pointer.Move, 0, seam)
	event(pointer.Press, pointer.ButtonPrimary, seam)
	to = seam.Add(image.Pt(0, -30))
	event(pointer.Move, pointer.ButtonPrimary, to)
	event(pointer.Release, 0, to)
	if got := a.set.FilesHeight; got != oldHeight+30 {
		t.Fatalf("outer divider gave dock height %d, want %d", got, oldHeight+30)
	}
	a.Flush()
	if got := store.Open(dir).Settings().ServerPanels; !slices.Equal(got, a.set.ServerPanels) {
		t.Fatalf("panel widths were not persisted: %v", got)
	}
}
