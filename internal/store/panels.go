package store

import "slices"

// PanelDock is the edge of the Server page where a panel is placed.
type PanelDock uint8

const (
	DockLeft PanelDock = iota
	DockRight
	DockTop
	DockBottom
)

type ServerPanelID string

const (
	PanelServer    ServerPanelID = "server"
	PanelCPU       ServerPanelID = "cpu"
	PanelMemory    ServerPanelID = "memory"
	PanelNetwork   ServerPanelID = "network"
	PanelDisks     ServerPanelID = "disks"
	PanelProcesses ServerPanelID = "processes"
	PanelFiles     ServerPanelID = "files"
	PanelTasks     ServerPanelID = "tasks"
)

// IsMonitor reports whether the panel belongs to the system-monitor group.
func (id ServerPanelID) IsMonitor() bool {
	return id != PanelFiles && id != PanelTasks
}

// ServerPanel stores a panel's location and visibility. Entries in the same
// dock appear in slice order.
type ServerPanel struct {
	ID         ServerPanelID `json:"id"`
	Dock       PanelDock     `json:"dock"`
	Hidden     bool          `json:"hidden,omitempty"`
	WidthShare float64       `json:"widthShare,omitempty"` // share of extra width in a horizontal dock; zero uses the default
}

func DefaultServerPanels() []ServerPanel {
	return []ServerPanel{
		{ID: PanelServer, Dock: DockLeft},
		{ID: PanelCPU, Dock: DockLeft},
		{ID: PanelMemory, Dock: DockLeft},
		{ID: PanelNetwork, Dock: DockLeft},
		{ID: PanelDisks, Dock: DockLeft},
		{ID: PanelProcesses, Dock: DockLeft},
		{ID: PanelFiles, Dock: DockBottom},
		{ID: PanelTasks, Dock: DockRight, Hidden: true},
	}
}

func (s *Settings) restoreServerPanels() {
	defaults := DefaultServerPanels()
	if len(s.ServerPanels) == 0 {
		for i := range defaults {
			if defaults[i].ID == PanelFiles {
				defaults[i].Hidden = !s.ShowFiles
			} else if defaults[i].ID.IsMonitor() {
				defaults[i].Hidden = !s.ShowSidebar
			}
		}
		s.ServerPanels = defaults
		return
	}

	panels := make([]ServerPanel, 0, len(defaults))
	seen := make(map[ServerPanelID]bool, len(defaults))
	for _, panel := range s.ServerPanels {
		i := slices.IndexFunc(defaults, func(p ServerPanel) bool { return p.ID == panel.ID })
		if i < 0 || seen[panel.ID] {
			continue
		}
		if panel.Dock > DockBottom {
			panel.Dock = defaults[i].Dock
		}
		panels = append(panels, panel)
		seen[panel.ID] = true
	}
	for _, panel := range defaults {
		if !seen[panel.ID] {
			panels = append(panels, panel)
		}
	}
	s.ServerPanels = panels
}
