package ui

import (
	"fmt"
	"image"
	"slices"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"nlrshell/internal/sshx"
	"nlrshell/internal/store"
)

type tasksView struct {
	sv           *sessionView
	seq          int
	list         widget.List
	buttons      map[int]*widget.Clickable
	clear, close widget.Clickable
}

// showNew opens the transfer panel when this session starts a new task.
func (tv *tasksView) showNew() {
	if seq := tv.sv.sess.Transfers.Seq(); seq != tv.seq {
		tv.seq = seq
		tv.sv.a.showServerPanels(store.PanelTasks, true)
	}
}

func (tv *tasksView) Layout(gtx layout.Context) layout.Dimensions {
	a := tv.sv.a
	th := a.th
	size := gtx.Constraints.Max
	transfers := tv.sv.sess.Transfers
	if tv.clear.Clicked(gtx) {
		transfers.Clear()
	}
	if tv.close.Clicked(gtx) {
		a.showServerPanels(store.PanelTasks, false)
		gtx.Execute(op.InvalidateCmd{})
	}
	list := transfers.List()
	// Unfinished transfers stay above finished ones: running, then queued,
	// each newest first as listed.
	rank := func(s sshx.TransferState) int {
		switch s {
		case sshx.TransferRunning:
			return 0
		case sshx.TransferQueued:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(list, func(x, y sshx.TransferInfo) int { return rank(x.State) - rank(y.State) })

	if tv.buttons == nil {
		tv.buttons = make(map[int]*widget.Clickable)
	}
	seen := map[int]bool{}
	for _, ti := range list {
		seen[ti.ID] = true
		clk := tv.buttons[ti.ID]
		if clk == nil {
			clk = new(widget.Clickable)
			tv.buttons[ti.ID] = clk
		}
		if clk.Clicked(gtx) {
			switch ti.State {
			case sshx.TransferQueued, sshx.TransferRunning:
				transfers.Cancel(ti.ID)
			case sshx.TransferDone:
				if !ti.Upload && !ti.Temp {
					revealInExplorer(ti.Local)
				}
			}
		}
	}
	for id := range tv.buttons {
		if !seen[id] {
			delete(tv.buttons, id)
		}
	}

	hdrH := gtx.Dp(26)
	gtx.Constraints = layout.Exact(size)
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints = layout.Exact(image.Pt(size.X, hdrH))
			layout.Inset{Left: 14, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return th.txtW(gtx, "传输任务", 11, th.Text3, font.SemiBold)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						finished := false
						for _, ti := range list {
							if ti.State != sshx.TransferQueued && ti.State != sshx.TransferRunning {
								finished = true
							}
						}
						if !finished {
							gtx = gtx.Disabled()
						}
						return th.iconButton(gtx, &tv.clear, icSweep, 22, 15, th.Text2, false, "清除已完成")
					}),
					hspace(2),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return th.iconButton(gtx, &tv.close, icClose, 22, 14, th.Text2, false, "关闭")
					}),
				)
			})
			fill(gtx.Ops, image.Rect(0, hdrH-max(gtx.Dp(1), 1), size.X, hdrH), th.Border)
			return layout.Dimensions{Size: image.Pt(size.X, hdrH)}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if len(list) == 0 {
				th.panelMessage(gtx, gtx.Constraints.Max.Y, icTransfer, th.Text3, "无任务")
				return layout.Dimensions{Size: gtx.Constraints.Max}
			}
			return th.list(gtx, &tv.list, len(list), func(gtx layout.Context, i int) layout.Dimensions {
				return tv.taskRow(gtx, list[i])
			})
		}),
	)
	return layout.Dimensions{Size: size}
}

func (tv *tasksView) taskRow(gtx layout.Context, ti sshx.TransferInfo) layout.Dimensions {
	th := tv.sv.a.th
	frac := float32(0)
	if ti.Total > 0 {
		frac = float32(ti.Done) / float32(ti.Total)
	}
	status, sc, barC := "", th.Text3, th.Accent
	switch ti.State {
	case sshx.TransferQueued:
		status = "排队中"
	case sshx.TransferRunning:
		status = fmt.Sprintf("%s / %s · %s", fmtBytes(uint64(ti.Done)), fmtBytes(uint64(ti.Total)), fmtRate(ti.Rate))
	case sshx.TransferDone:
		status, frac = fmtBytes(uint64(ti.Total)), 1
	case sshx.TransferFailed:
		status, sc, barC = ti.Err, th.Danger, th.Danger
	case sshx.TransferCanceled:
		status, barC = "已取消", th.Text3
	}
	ic, c := icDownload, th.Accent
	if ti.Upload {
		ic, c = icUpload, th.Blue
	}
	switch ti.State {
	case sshx.TransferFailed:
		c = th.Danger
	case sshx.TransferCanceled:
		c = th.Text3
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return layout.Inset{Left: 14, Right: 6, Top: 7, Bottom: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return drawIcon(gtx, ic, 16, c) }),
			hspace(10),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return column(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return th.txt(gtx, ti.Name, 13, th.Text) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						const markerSize = 16
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return th.progress(gtx, frac, 3, barC)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if ti.State != sshx.TransferDone {
									return layout.Spacer{Height: markerSize}.Layout(gtx)
								}
								return layout.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return drawIcon(gtx, icDone, markerSize, barC)
								})
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return th.txt(gtx, status, 11, sc) }),
				)
			}),
			hspace(4),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				clk := tv.buttons[ti.ID]
				switch ti.State {
				case sshx.TransferQueued, sshx.TransferRunning:
					return th.iconButton(gtx, clk, icClose, 26, 15, th.Text2, false, "取消")
				case sshx.TransferDone:
					if !ti.Upload && !ti.Temp {
						return th.iconButton(gtx, clk, icOpen, 26, 15, th.Text2, false, "打开位置")
					}
				}
				return layout.Dimensions{Size: image.Pt(gtx.Dp(26), gtx.Dp(26))}
			}),
		)
	})
}
