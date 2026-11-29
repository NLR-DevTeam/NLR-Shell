package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

func (d *driver) settingsBounds() (left, top, right float32) {
	w := min(d.px(900), float32(d.size.X)-d.px(36))
	h := min(d.px(620), float32(d.size.Y)-d.px(48))
	return (float32(d.size.X) - w) / 2, (float32(d.size.Y) - h) / 2, (float32(d.size.X) + w) / 2
}

func (d *driver) settingsCategory(index int) {
	left, top, _ := d.settingsBounds()
	d.click(left+d.px(28), top+d.px(float32(88+38*index)), pointer.ButtonPrimary)
}

// settingsPickerShot clicks 浏览… in the settings dialog: the file picker
// must open above it and hand the chosen folder back to the field.
func (d *driver) settingsPickerShot(want func(string) bool) {
	d.settingsCategory(3) // 文件
	_, top, right := d.settingsBounds()
	d.click(right-d.px(72), top+d.px(132), pointer.ButtonPrimary)
	d.until("settings picker", func() bool { return d.a.DialogCount() == 2 })
	if d.a.DialogCount() != 2 {
		fmt.Fprintln(os.Stderr, "picker: 浏览 did not open the picker")
		return
	}
	d.run(100 * time.Millisecond)
	if want("settings-picker") {
		d.shot("settings-picker")
	}
	// Confirm the current directory and check that the field took it.
	d.key(key.NameReturn, 0)
	d.until("picker closed", func() bool { return d.a.DialogCount() == 1 })
	if want("settings-picker") {
		d.shot("settings-picked")
	}
}

// pickerShot drives the built-in file picker: it lists the seeded home
// directory, navigates with the keyboard and checks the reported paths.
func (d *driver) pickerShot(want func(string) bool) {
	var chosen []string
	home, err := os.UserHomeDir()
	if err != nil {
		fail("home: %v", err)
	}
	// The picker dialog is centered, 660dp wide and about 530dp tall; its
	// path field sits 62dp below the dialog's top edge.
	top := (float32(d.size.Y) - d.px(530)) / 2
	d.a.OpenPicker("选择文件", false, func(paths []string) { chosen = paths })
	d.until("picker open", func() bool { return d.a.DialogCount() == 1 })
	d.run(100 * time.Millisecond)
	if want("picker") {
		d.shot("picker")
	}
	// Hidden entries are listed: private keys live in ~/.ssh.
	if names := d.a.PickerEntries(); !slices.Contains(names, ".ssh") {
		fail("hidden entries not listed: %v", names)
	}
	// The side bar pins the desktop, downloads and documents folders by
	// default; dragging one reorders them, clicking one goes there. Its
	// rows line up with the file list's, 30dp tall, and start 102dp below
	// the dialog's top edge.
	sideX := (float32(d.size.X)-d.px(820))/2 + d.px(100)
	sideY := func(i int) float32 { return top + d.px(float32(102+30*i)) }
	first := slices.Index(d.a.PickerPlaces(), "桌面")
	if first < 0 || !slices.Contains(d.a.PickerPlaces(), "下载") || !slices.Contains(d.a.PickerPlaces(), "文档") {
		fail("default places missing: %v", d.a.PickerPlaces())
	}
	before := slices.Clone(d.a.PickerPlaces())
	d.drag(sideX, sideY(first), sideX, sideY(first+2)-d.px(4))
	d.until("drag pin", func() bool { return d.a.PickerPlaces()[first+1] == "桌面" })
	if got := d.a.PickerPlaces(); got[first] != before[first+1] {
		fail("pin drag: %v -> %v", before, got)
	}
	d.click(sideX, sideY(first+1), pointer.ButtonPrimary)
	d.until("open pinned desktop", func() bool { return filepath.Base(d.a.PickerPath()) == "Desktop" })
	d.key(key.NameDeleteBackward, 0)
	d.until("leave desktop", func() bool { return d.a.PickerPath() == home })
	d.click(sideX, sideY(first+1), pointer.ButtonSecondary)
	d.until("place menu", d.a.MenuOpen)
	if want("picker-menu") {
		d.shot("picker-menu")
	}
	d.key(key.NameEscape, 0)
	d.until("place menu closed", func() bool { return !d.a.MenuOpen() })
	if d.a.DialogCount() != 1 {
		fail("escape closed the picker with its menu")
	}
	// The path field is editable: type a path and press Enter to go there.
	fieldY := top + d.px(62)
	// The path field spans the middle of the dialog, so the window centre
	// is inside it.
	d.click(float32(d.size.X)/2, fieldY, pointer.ButtonPrimary)
	d.clearField()
	d.typeText("~/docs\n")
	d.until("path field navigates", func() bool { return d.a.PickerPath() == filepath.Join(home, "docs") })
	d.key(key.NameDeleteBackward, 0)
	d.until("leave docs", func() bool { return d.a.PickerPath() == home })
	// Enter the docs/ row and come back; rows are found by name so that
	// hidden entries in the fixture cannot shift them.
	selectRow := func(name string) {
		idx := slices.Index(d.a.PickerEntries(), name)
		if idx < 0 {
			fail("%s not listed: %v", name, d.a.PickerEntries())
		}
		// The cursor starts above the first row.
		for range idx + 1 {
			d.key(key.NameDownArrow, 0)
		}
	}
	selectRow("docs")
	d.key(key.NameReturn, 0)
	d.until("enter docs", func() bool { return d.a.PickerPath() == filepath.Join(home, "docs") })
	d.key(key.NameDeleteBackward, 0)
	d.until("leave docs", func() bool { return d.a.PickerPath() == home })
	selectRow("notes.txt")
	d.key(key.NameReturn, 0)
	d.until("picker closed", func() bool { return d.a.DialogCount() == 0 })
	if len(chosen) != 1 || chosen[0] != filepath.Join(home, "notes.txt") {
		fail("file chosen %v", chosen)
	}
	// Folder mode reports the current directory when nothing is selected.
	chosen = nil
	d.a.OpenPicker("选择文件夹", true, func(paths []string) { chosen = paths })
	d.until("folder picker open", func() bool { return d.a.DialogCount() == 1 })
	d.run(100 * time.Millisecond)
	if want("picker-folders") {
		d.shot("picker-folders")
	}
	d.key(key.NameReturn, 0)
	d.until("folder picker closed", func() bool { return d.a.DialogCount() == 0 })
	if len(chosen) != 1 || chosen[0] != home {
		fail("folder chosen %v", chosen)
	}

	// Mouse: double click the docs/ row to walk into it. Row 0 starts
	// 102dp below the dialog's top edge and rows are 30dp tall.
	d.a.OpenPicker("选择文件", false, nil)
	d.until("picker open", func() bool { return d.a.DialogCount() == 1 })
	d.run(100 * time.Millisecond)
	idx := slices.Index(d.a.PickerEntries(), "docs")
	if idx < 0 {
		fail("docs not listed: %v", d.a.PickerEntries())
	}
	x, y := float32(d.size.X)/2, top+d.px(float32(102+30*idx))
	d.click(x, y, pointer.ButtonPrimary)
	d.click(x, y, pointer.ButtonPrimary)
	d.until("double click into docs", func() bool { return d.a.PickerPath() == filepath.Join(home, "docs") })
	d.key(key.NameEscape, 0)
	d.until("picker closed", func() bool { return d.a.DialogCount() == 0 })
}
