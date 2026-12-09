package main

import (
	"fmt"
	"strings"
	"time"

	"binbrowse/pkg/gfx"
	"binbrowse/pkg/guest"
	"binbrowse/pkg/proto"
)

type CheckItem struct {
	Text string
	Done bool
}

type NoteCard struct {
	ID         int
	Title      string
	Body       string // used when IsList == false
	IsList     bool
	Items      []CheckItem
	Pinned     bool
	ColorIdx   int
	HasRemind  bool
	PaletteRow bool
}

var cardColors = []gfx.Color{
	gfx.Hex(0xFFFFFF), // Pure White
	gfx.Hex(0xFEF9C3), // Soft Cream
	gfx.Hex(0xDCFCE7), // Soft Mint
	gfx.Hex(0xE0F2FE), // Soft Sky
	gfx.Hex(0xF3E8FF), // Soft Lavender
	gfx.Hex(0xFFE4E6), // Soft Rose
	gfx.Hex(0xF1F5F9), // Cool Mist
}

type cardLayout struct {
	cardIdx     int
	rect        gfx.Rect
	pinRect     gfx.Rect
	selectRect  gfx.Rect
	checkRects  []gfx.Rect
	delRects    []gfx.Rect
	addRowRect  gfx.Rect // inline "+ List item" input inside checklist cards
	btnPalette  gfx.Rect
	btnRemind   gfx.Rect
	btnToggleLs gfx.Rect
	btnArchive  gfx.Rect
	swatchRects []gfx.Rect
}

type focusTarget int

const (
	focusNone focusTarget = iota
	focusComposer
	focusCardInline
)

type NotesApp struct {
	rt *guest.Runtime

	cards        []NoteCard
	nextID       int
	selectedID   int
	hoveredID    int
	filterMode   int // 0=All, 1=Pinned, 2=Checklists
	composerTxt  string
	composerList bool // true = create Checklist card, false = create Note card

	focus        focusTarget
	inlineCardID int
	inlineTxt    string

	cursorOn     bool
	mx, my       int
	lastHoverKey string

	// Layout rects
	composerBox gfx.Rect
	btnModeNote gfx.Rect
	btnModeList gfx.Rect
	btnCreate   gfx.Rect
	tabAll      gfx.Rect
	tabPinned   gfx.Rect
	tabLists    gfx.Rect
	layouts     []cardLayout
}

func (a *NotesApp) Init(rt *guest.Runtime) {
	a.rt = rt
	a.focus = focusCardInline
	a.inlineCardID = 1
	a.cursorOn = true
	a.selectedID = 1
	a.composerList = true
	a.nextID = 5

	a.cards = []NoteCard{
		{
			ID:     1,
			Title:  "Launch Checklist",
			IsList: true,
			Pinned: true,
			Items: []CheckItem{
				{Text: "Open Sans TrueType typography", Done: true},
				{Text: "Hardware GPU 3D at 120 FPS", Done: true},
				{Text: "Drag tabs to reorder or detach", Done: false},
				{Text: "Click checkboxes or type below", Done: false},
			},
		},
		{
			ID:     2,
			Title:  "Lorem Ipsum",
			IsList: false,
			Body:   "Clean modern typography, crisp 1px borders, and soft shadows—rendered straight from a static ELF binary inside an isolated MicroVM.",
		},
		{
			ID:       3,
			Title:    "Weekend Groceries",
			IsList:   true,
			ColorIdx: 1,
			Items: []CheckItem{
				{Text: "Fresh coffee beans", Done: false},
				{Text: "Sourdough bread", Done: false},
				{Text: "Olive oil", Done: true},
			},
		},
		{
			ID:        4,
			Title:     "Shortcuts & Tips",
			IsList:    false,
			ColorIdx:  3,
			HasRemind: true,
			Body:      "Ctrl+T for a new tab, Ctrl+N for a new window, drag tabs between windows to merge, F11 for fullscreen, F12 for FPS & DevTools.",
		},
	}

	a.relayout(rt.Width, rt.Height)
	rt.SetTitle("Notes — Checklists & Cards")
	rt.Log("NotesApp initialized (%d cards)", len(a.cards))
}

func (a *NotesApp) OnResize(w, h int) {
	a.relayout(w, h)
}

func (a *NotesApp) visibleIndices() []int {
	var pinned, rest []int
	for i, c := range a.cards {
		if a.filterMode == 1 && !c.Pinned {
			continue
		}
		if a.filterMode == 2 && !c.IsList {
			continue
		}
		if c.Pinned {
			pinned = append(pinned, i)
		} else {
			rest = append(rest, i)
		}
	}
	return append(pinned, rest...)
}

func (a *NotesApp) relayout(w, h int) {
	a.tabAll = gfx.Rect{X: w - 274, Y: 14, W: 60, H: 30}
	a.tabPinned = gfx.Rect{X: w - 208, Y: 14, W: 80, H: 30}
	a.tabLists = gfx.Rect{X: w - 122, Y: 14, W: 98, H: 30}

	cw := min(640, max(400, w-64))
	cx := (w - cw) / 2
	cy := 78
	a.composerBox = gfx.Rect{X: cx, Y: cy, W: cw, H: 46}
	a.btnCreate = gfx.Rect{X: cx + cw - 72, Y: cy + 7, W: 64, H: 32}
	a.btnModeList = gfx.Rect{X: a.btnCreate.X - 84, Y: cy + 7, W: 78, H: 32}
	a.btnModeNote = gfx.Rect{X: a.btnModeList.X - 60, Y: cy + 7, W: 54, H: 32}

	gridW := min(960, max(320, w-64))
	cols := 3
	if gridW < 740 {
		cols = 2
	}
	if gridW < 460 {
		cols = 1
	}
	gap := 18
	colW := (gridW - gap*(cols-1)) / cols
	startX := (w - gridW) / 2
	colY := make([]int, cols)
	for i := range colY {
		colY[i] = 150
	}

	vis := a.visibleIndices()
	a.layouts = a.layouts[:0]
	for _, idx := range vis {
		card := a.cards[idx]
		bestCol := 0
		for c := 1; c < cols; c++ {
			if colY[c] < colY[bestCol] {
				bestCol = c
			}
		}

		cardH := 56
		if card.IsList {
			// Each item + inline "+ List item" row
			cardH += len(card.Items)*30 + 36
		} else {
			lines := max(1, (len(card.Body)*8)/(max(120, colW-36))+1)
			if lines > 5 {
				lines = 5
			}
			cardH += lines*22 + 16
		}
		if card.HasRemind {
			cardH += 30
		}
		if card.PaletteRow {
			cardH += 34
		}
		cardH += 44

		x := startX + bestCol*(colW+gap)
		y := colY[bestCol]
		r := gfx.Rect{X: x, Y: y, W: colW, H: cardH}

		lay := cardLayout{
			cardIdx:    idx,
			rect:       r,
			selectRect: gfx.Rect{X: x - 10, Y: y - 10, W: 24, H: 24},
			pinRect:    gfx.Rect{X: x + colW - 38, Y: y + 10, W: 28, H: 28},
		}

		if card.IsList {
			lay.checkRects = make([]gfx.Rect, len(card.Items))
			lay.delRects = make([]gfx.Rect, len(card.Items))
			for j := range card.Items {
				iy := y + 52 + j*30
				lay.checkRects[j] = gfx.Rect{X: x + 14, Y: iy, W: colW - 52, H: 26}
				lay.delRects[j] = gfx.Rect{X: x + colW - 34, Y: iy + 2, W: 22, H: 22}
			}
			addY := y + 52 + len(card.Items)*30 + 2
			lay.addRowRect = gfx.Rect{X: x + 14, Y: addY, W: colW - 28, H: 28}
		}

		barY := y + cardH - 36
		lay.btnPalette = gfx.Rect{X: x + 14, Y: barY, W: 28, H: 28}
		lay.btnRemind = gfx.Rect{X: x + 50, Y: barY, W: 28, H: 28}
		lay.btnToggleLs = gfx.Rect{X: x + 86, Y: barY, W: 28, H: 28}
		lay.btnArchive = gfx.Rect{X: x + colW - 40, Y: barY, W: 28, H: 28}

		if card.PaletteRow {
			swY := barY - 30
			lay.swatchRects = make([]gfx.Rect, len(cardColors))
			for s := range cardColors {
				lay.swatchRects[s] = gfx.Rect{X: x + 16 + s*28, Y: swY, W: 22, H: 22}
			}
		}

		a.layouts = append(a.layouts, lay)
		colY[bestCol] = y + cardH + gap
	}
}

func (a *NotesApp) submitComposer() {
	txt := strings.TrimSpace(a.composerTxt)
	if txt == "" {
		return
	}
	newCard := NoteCard{
		ID:     a.nextID,
		IsList: a.composerList,
	}
	if a.composerList {
		if before, after, ok := strings.Cut(txt, ":"); ok && strings.TrimSpace(before) != "" {
			newCard.Title = strings.TrimSpace(before)
			for _, part := range strings.Split(after, ",") {
				if p := strings.TrimSpace(part); p != "" {
					newCard.Items = append(newCard.Items, CheckItem{Text: p})
				}
			}
		} else {
			newCard.Title = txt
		}
		a.focus = focusCardInline
		a.inlineCardID = newCard.ID
		a.inlineTxt = ""
	} else {
		if before, after, ok := strings.Cut(txt, ":"); ok && strings.TrimSpace(before) != "" && strings.TrimSpace(after) != "" {
			newCard.Title = strings.TrimSpace(before)
			newCard.Body = strings.TrimSpace(after)
		} else {
			newCard.Title = txt
			newCard.Body = "Created inside an isolated MicroVM."
		}
	}
	a.cards = append([]NoteCard{newCard}, a.cards...)
	a.selectedID = newCard.ID
	a.nextID++
	a.composerTxt = ""
	a.relayout(a.rt.Width, a.rt.Height)
	a.rt.Log("Created card: %q (checklist=%v)", newCard.Title, newCard.IsList)
	a.rt.RequestRedraw()
}

func (a *NotesApp) submitInlineItem() {
	txt := strings.TrimSpace(a.inlineTxt)
	if txt == "" {
		return
	}
	for i := range a.cards {
		if a.cards[i].ID == a.inlineCardID && a.cards[i].IsList {
			a.cards[i].Items = append(a.cards[i].Items, CheckItem{Text: txt})
			a.inlineTxt = ""
			a.relayout(a.rt.Width, a.rt.Height)
			a.rt.Log("Added checklist item to %q: %q", a.cards[i].Title, txt)
			a.rt.RequestRedraw()
			return
		}
	}
}

func (a *NotesApp) hoverKey(x, y int) (int, string) {
	switch {
	case a.tabAll.Contains(x, y):
		return 0, "tab-all"
	case a.tabPinned.Contains(x, y):
		return 0, "tab-pin"
	case a.tabLists.Contains(x, y):
		return 0, "tab-list"
	case a.btnCreate.Contains(x, y):
		return 0, "btn-add"
	case a.btnModeList.Contains(x, y):
		return 0, "btn-mlist"
	case a.btnModeNote.Contains(x, y):
		return 0, "btn-mnote"
	}
	for _, lay := range a.layouts {
		if !lay.rect.Contains(x, y) && !lay.selectRect.Contains(x, y) {
			continue
		}
		id := a.cards[lay.cardIdx].ID
		switch {
		case lay.pinRect.Contains(x, y):
			return id, "pin"
		case lay.btnPalette.Contains(x, y):
			return id, "pal"
		case lay.btnRemind.Contains(x, y):
			return id, "rem"
		case lay.btnToggleLs.Contains(x, y):
			return id, "tgl"
		case lay.btnArchive.Contains(x, y):
			return id, "arc"
		case lay.addRowRect.W > 0 && lay.addRowRect.Contains(x, y):
			return id, "addrow"
		}
		for j, dr := range lay.delRects {
			if dr.Contains(x, y) {
				return id, fmt.Sprintf("del-%d", j)
			}
		}
		for j, cr := range lay.checkRects {
			if cr.Contains(x, y) {
				return id, fmt.Sprintf("chk-%d", j)
			}
		}
		return id, "card"
	}
	return 0, ""
}

func (a *NotesApp) OnMouseMove(x, y int, _ uint8) {
	a.mx, a.my = x, y
	newHover, sub := a.hoverKey(x, y)
	key := sub
	if newHover != 0 {
		key = fmt.Sprintf("%d:%s", newHover, sub)
	}
	if newHover != a.hoveredID || key != a.lastHoverKey {
		a.hoveredID = newHover
		a.lastHoverKey = key
		a.rt.RequestRedraw()
	}
}

func (a *NotesApp) OnMouseButton(x, y int, button uint8, down bool) {
	if !down || button != proto.MouseLeft {
		return
	}
	switch {
	case a.tabAll.Contains(x, y):
		a.filterMode = 0
		a.relayout(a.rt.Width, a.rt.Height)
		a.rt.RequestRedraw()
		return
	case a.tabPinned.Contains(x, y):
		a.filterMode = 1
		a.relayout(a.rt.Width, a.rt.Height)
		a.rt.RequestRedraw()
		return
	case a.tabLists.Contains(x, y):
		a.filterMode = 2
		a.relayout(a.rt.Width, a.rt.Height)
		a.rt.RequestRedraw()
		return
	case a.btnCreate.Contains(x, y):
		a.submitComposer()
		return
	case a.btnModeList.Contains(x, y):
		a.composerList = true
		a.focus = focusComposer
		a.rt.RequestRedraw()
		return
	case a.btnModeNote.Contains(x, y):
		a.composerList = false
		a.focus = focusComposer
		a.rt.RequestRedraw()
		return
	case a.composerBox.Contains(x, y):
		a.focus = focusComposer
		a.rt.RequestRedraw()
		return
	}

	for _, lay := range a.layouts {
		if !lay.rect.Contains(x, y) && !lay.selectRect.Contains(x, y) {
			continue
		}
		idx := lay.cardIdx
		a.selectedID = a.cards[idx].ID

		if lay.pinRect.Contains(x, y) {
			a.cards[idx].Pinned = !a.cards[idx].Pinned
			a.relayout(a.rt.Width, a.rt.Height)
			a.rt.RequestRedraw()
			return
		}
		if lay.btnPalette.Contains(x, y) {
			a.cards[idx].PaletteRow = !a.cards[idx].PaletteRow
			a.relayout(a.rt.Width, a.rt.Height)
			a.rt.RequestRedraw()
			return
		}
		if lay.btnRemind.Contains(x, y) {
			a.cards[idx].HasRemind = !a.cards[idx].HasRemind
			a.relayout(a.rt.Width, a.rt.Height)
			a.rt.RequestRedraw()
			return
		}
		if lay.btnToggleLs.Contains(x, y) {
			if a.cards[idx].IsList {
				// Convert checklist back to note
				var parts []string
				for _, it := range a.cards[idx].Items {
					parts = append(parts, it.Text)
				}
				a.cards[idx].IsList = false
				a.cards[idx].Body = strings.Join(parts, ", ")
				if a.inlineCardID == a.cards[idx].ID {
					a.focus = focusNone
				}
			} else {
				// Convert note into interactive checklist & focus inline input
				a.cards[idx].IsList = true
				a.cards[idx].Items = nil
				if strings.TrimSpace(a.cards[idx].Body) != "" {
					a.cards[idx].Items = append(a.cards[idx].Items, CheckItem{Text: a.cards[idx].Body})
					a.cards[idx].Body = ""
				}
				a.focus = focusCardInline
				a.inlineCardID = a.cards[idx].ID
				a.inlineTxt = ""
			}
			a.relayout(a.rt.Width, a.rt.Height)
			a.rt.RequestRedraw()
			return
		}
		if lay.btnArchive.Contains(x, y) {
			if a.inlineCardID == a.cards[idx].ID {
				a.focus = focusNone
			}
			a.cards = append(a.cards[:idx], a.cards[idx+1:]...)
			a.relayout(a.rt.Width, a.rt.Height)
			a.rt.RequestRedraw()
			return
		}
		for s, sr := range lay.swatchRects {
			if sr.Contains(x, y) {
				a.cards[idx].ColorIdx = s
				a.cards[idx].PaletteRow = false
				a.relayout(a.rt.Width, a.rt.Height)
				a.rt.RequestRedraw()
				return
			}
		}
		// Delete individual checklist item
		for j, dr := range lay.delRects {
			if dr.Contains(x, y) {
				items := a.cards[idx].Items
				a.cards[idx].Items = append(items[:j], items[j+1:]...)
				a.relayout(a.rt.Width, a.rt.Height)
				a.rt.RequestRedraw()
				return
			}
		}
		// Toggle checkbox item!
		for j, cr := range lay.checkRects {
			if cr.Contains(x, y) {
				a.cards[idx].Items[j].Done = !a.cards[idx].Items[j].Done
				a.rt.Log("Toggled %q -> done=%v", a.cards[idx].Items[j].Text, a.cards[idx].Items[j].Done)
				a.rt.RequestRedraw()
				return
			}
		}
		// Focus inline "+ List item" input inside this checklist card!
		if lay.addRowRect.W > 0 && lay.addRowRect.Contains(x, y) {
			if a.inlineCardID != a.cards[idx].ID {
				a.inlineTxt = ""
			}
			a.focus = focusCardInline
			a.inlineCardID = a.cards[idx].ID
			a.cursorOn = true
			a.rt.RequestRedraw()
			return
		}
		a.rt.RequestRedraw()
		return
	}
	a.focus = focusNone
	a.rt.RequestRedraw()
}

func (a *NotesApp) OnKey(keycode uint32, r rune, down bool, _ uint8) {
	if !down || a.focus == focusNone {
		return
	}
	if keycode == 27 { // Escape
		a.focus = focusNone
		a.rt.RequestRedraw()
		return
	}
	if a.focus == focusComposer {
		if keycode == 8 { // Backspace
			if len(a.composerTxt) > 0 {
				a.composerTxt = a.composerTxt[:len(a.composerTxt)-1]
				a.rt.RequestRedraw()
			}
			return
		}
		if keycode == 13 || keycode == 1073741912 { // Enter
			a.submitComposer()
			return
		}
		if r >= 32 && r < 127 && len(a.composerTxt) < 90 {
			a.composerTxt += string(r)
			a.rt.RequestRedraw()
		}
		return
	}
	if a.focus == focusCardInline {
		if keycode == 8 { // Backspace
			if len(a.inlineTxt) > 0 {
				a.inlineTxt = a.inlineTxt[:len(a.inlineTxt)-1]
				a.rt.RequestRedraw()
			}
			return
		}
		if keycode == 13 || keycode == 1073741912 { // Enter
			a.submitInlineItem()
			return
		}
		if r >= 32 && r < 127 && len(a.inlineTxt) < 64 {
			a.inlineTxt += string(r)
			a.rt.RequestRedraw()
		}
	}
}

func (a *NotesApp) OnTick(_ time.Time) {
	if a.focus != focusNone {
		a.cursorOn = !a.cursorOn
		a.rt.RequestRedraw()
	}
}

func (a *NotesApp) Render(c *gfx.Canvas) {
	c.Clear(gfx.Hex(0xFFFFFF))

	// Clean top header bar
	c.FillRect(0, 57, c.W, 1, gfx.Hex(0xE2E8F0))

	// Clean neutral Indigo notebook app mark (original Binned Notes branding)
	c.FillRoundedRectAA(22, 13, 32, 32, 8, gfx.Hex(0x4F46E5))
	c.DrawLineAA(31, 23, 45, 23, 1.8, gfx.Hex(0xFFFFFF))
	c.DrawLineAA(31, 29, 45, 29, 1.8, gfx.Hex(0xFFFFFF))
	c.DrawLineAA(31, 35, 40, 35, 1.8, gfx.Hex(0xFFFFFF))
	c.DrawSans(64, 16, "Notes", 20, true, gfx.Hex(0x1E293B))

	// Filter pills
	a.drawTopPill(c, a.tabAll, "All", a.filterMode == 0)
	a.drawTopPill(c, a.tabPinned, "Pinned", a.filterMode == 1)
	a.drawTopPill(c, a.tabLists, "Checklists", a.filterMode == 2)

	// Centered composer bar with soft Material shadow
	cb := a.composerBox
	c.DrawSoftShadow(float64(cb.X), float64(cb.Y), float64(cb.W), float64(cb.H), 8, 7, 2, 28)
	c.FillRoundedRectAA(float64(cb.X), float64(cb.Y), float64(cb.W), float64(cb.H), 8, gfx.Hex(0xFFFFFF))
	borderCol := gfx.Hex(0xCBD5E1)
	if a.focus == focusComposer {
		borderCol = gfx.Hex(0x4F46E5)
	}
	c.StrokeRoundedRectAA(float64(cb.X), float64(cb.Y), float64(cb.W), float64(cb.H), 8, 1.2, borderCol)

	textMaxW := a.btnModeNote.X - cb.X - 24
	if a.composerTxt == "" {
		ph := "New note... (Title: body)"
		if a.composerList {
			ph = "New checklist title... (press Enter)"
		}
		ph = gfx.TruncateSans(ph, 14, false, textMaxW)
		c.DrawSans(cb.X+16, cb.Y+13, ph, 14, false, gfx.Hex(0x64748B))
		if a.focus == focusComposer && a.cursorOn {
			c.FillRect(cb.X+15, cb.Y+13, 1, 20, gfx.Hex(0x1E293B))
		}
	} else {
		disp := gfx.TruncateSans(a.composerTxt, 14, false, textMaxW)
		adv := c.DrawSans(cb.X+16, cb.Y+13, disp, 14, false, gfx.Hex(0x0F172A))
		if a.focus == focusComposer && a.cursorOn {
			c.FillRect(cb.X+16+adv+1, cb.Y+13, 1, 20, gfx.Hex(0x0F172A))
		}
	}

	// Clear labeled mode toggles: Note | Checklist
	a.drawModeBtn(c, a.btnModeNote, "Note", !a.composerList)
	a.drawModeBtn(c, a.btnModeList, "Checklist", a.composerList)

	addBg := gfx.Hex(0xF1F5F9)
	addFg := gfx.Hex(0x475569)
	if a.composerTxt != "" {
		addBg = gfx.Hex(0x4F46E5)
		addFg = gfx.Hex(0xFFFFFF)
	} else if a.btnCreate.Contains(a.mx, a.my) {
		addBg = gfx.Hex(0xE2E8F0)
	}
	c.FillRoundedRectAA(float64(a.btnCreate.X), float64(a.btnCreate.Y), float64(a.btnCreate.W), float64(a.btnCreate.H), 6, addBg)
	c.DrawSansCentered(a.btnCreate, "Add", 13, true, addFg)

	for _, lay := range a.layouts {
		a.renderCard(c, lay)
	}
}

func (a *NotesApp) renderCard(c *gfx.Canvas, lay cardLayout) {
	card := a.cards[lay.cardIdx]
	r := lay.rect
	selected := card.ID == a.selectedID
	hovered := card.ID == a.hoveredID
	inlineActive := a.focus == focusCardInline && a.inlineCardID == card.ID
	bg := cardColors[card.ColorIdx%len(cardColors)]

	if hovered || selected || inlineActive {
		c.DrawSoftShadow(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 8, 7, 2, 26)
	}

	c.FillRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 8, bg)
	borderCol := gfx.Hex(0xDADCE0)
	if card.ColorIdx > 0 {
		borderCol = gfx.RGBA(0, 0, 0, 26)
	}
	if inlineActive {
		borderCol = gfx.Hex(0x818CF8)
	} else if selected {
		borderCol = gfx.Hex(0xCBD5E1)
	}
	c.StrokeRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 8, 1.1, borderCol)

	// Top-left selection badge
	if selected || hovered {
		c.FillCircleAA(float64(r.X)+1, float64(r.Y)+1, 10, gfx.Hex(0x111827))
		c.DrawLineAA(float64(r.X)-3.3, float64(r.Y)+1.1, float64(r.X)-0.4, float64(r.Y)+4.0, 1.8, gfx.Hex(0xFFFFFF))
		c.DrawLineAA(float64(r.X)-0.4, float64(r.Y)+4.0, float64(r.X)+5.0, float64(r.Y)-2.0, 1.8, gfx.Hex(0xFFFFFF))
	}

	// Title + optional checklist progress counter
	titleMaxW := r.W - 62
	if card.IsList && len(card.Items) > 0 {
		done := 0
		for _, it := range card.Items {
			if it.Done {
				done++
			}
		}
		cnt := fmt.Sprintf("%d/%d", done, len(card.Items))
		cw, _ := gfx.MeasureSans(cnt, 11.5, true)
		c.DrawSans(r.X+r.W-44-cw, r.Y+18, cnt, 11.5, true, gfx.Hex(0x64748B))
		titleMaxW -= cw + 10
	}
	title := gfx.TruncateSans(card.Title, 16.5, true, max(60, titleMaxW))
	c.DrawSans(r.X+18, r.Y+14, title, 16.5, true, gfx.Hex(0x0F172A))

	if card.Pinned || hovered || selected {
		if lay.pinRect.Contains(a.mx, a.my) {
			c.FillCircleAA(float64(lay.pinRect.X+lay.pinRect.W/2), float64(lay.pinRect.Y+lay.pinRect.H/2), 13, gfx.RGBA(0, 0, 0, 16))
		}
		drawPinIcon(c, float64(lay.pinRect.X+lay.pinRect.W/2), float64(lay.pinRect.Y+lay.pinRect.H/2), card.Pinned, gfx.Hex(0x64748B))
	}

	contentY := r.Y + 52
	if card.IsList {
		for j, item := range card.Items {
			cr := lay.checkRects[j]
			dr := lay.delRects[j]
			rowHover := cr.Contains(a.mx, a.my) || dr.Contains(a.mx, a.my)
			if rowHover {
				c.FillRoundedRectAA(float64(cr.X-2), float64(cr.Y-1), float64(r.W-24), float64(cr.H+2), 5, gfx.RGBA(0, 0, 0, 10))
			}

			bx := float64(cr.X + 4)
			by := float64(cr.Y + 4)
			if item.Done {
				c.FillRoundedRectAA(bx, by, 15, 15, 3, gfx.Hex(0x4F46E5))
				c.DrawLineAA(bx+3.5, by+7.8, bx+6.3, by+10.8, 1.8, gfx.Hex(0xFFFFFF))
				c.DrawLineAA(bx+6.3, by+10.8, bx+11.6, by+4.5, 1.8, gfx.Hex(0xFFFFFF))
			} else {
				c.StrokeRoundedRectAA(bx, by, 15, 15, 3, 1.6, gfx.Hex(0x64748B))
			}

			txtCol := gfx.Hex(0x1E293B)
			if item.Done {
				txtCol = gfx.Hex(0x64748B)
			}
			label := gfx.TruncateSans(item.Text, 13.8, false, cr.W-34)
			adv := c.DrawSans(cr.X+28, cr.Y+2, label, 13.8, false, txtCol)
			if item.Done {
				c.FillRect(cr.X+28, cr.Y+12, adv, 1, gfx.Hex(0x64748B))
			}

			// Per-item delete button on hover
			if rowHover {
				dx := float64(dr.X + dr.W/2)
				dy := float64(dr.Y + dr.H/2)
				dcol := gfx.Hex(0x94A3B8)
				if dr.Contains(a.mx, a.my) {
					c.FillCircleAA(dx, dy, 10, gfx.RGBA(239, 68, 68, 28))
					dcol = gfx.Hex(0xEF4444)
				}
				c.DrawLineAA(dx-3.2, dy-3.2, dx+3.2, dy+3.2, 1.4, dcol)
				c.DrawLineAA(dx-3.2, dy+3.2, dx+3.2, dy-3.2, 1.4, dcol)
			}
		}

		// Inline "+ List item" interactive input directly inside the checklist card!
		ar := lay.addRowRect
		if inlineActive {
			c.FillRoundedRectAA(float64(ar.X), float64(ar.Y), float64(ar.W), float64(ar.H), 6, gfx.RGBA(79, 70, 229, 14))
			c.StrokeRoundedRectAA(float64(ar.X), float64(ar.Y), float64(ar.W), float64(ar.H), 6, 1.1, gfx.Hex(0x818CF8))
		} else if ar.Contains(a.mx, a.my) {
			c.FillRoundedRectAA(float64(ar.X), float64(ar.Y), float64(ar.W), float64(ar.H), 6, gfx.RGBA(0, 0, 0, 10))
		}
		// Small "+" glyph
		pcx, pcy := float64(ar.X+11), float64(ar.Y+ar.H/2)
		pcol := gfx.Hex(0x64748B)
		if inlineActive {
			pcol = gfx.Hex(0x4F46E5)
		}
		c.DrawLineAA(pcx-4, pcy, pcx+4, pcy, 1.5, pcol)
		c.DrawLineAA(pcx, pcy-4, pcx, pcy+4, 1.5, pcol)

		inMaxW := ar.W - 34
		if inlineActive && a.inlineTxt != "" {
			disp := gfx.TruncateSans(a.inlineTxt, 13.5, false, inMaxW)
			adv := c.DrawSans(ar.X+26, ar.Y+5, disp, 13.5, false, gfx.Hex(0x0F172A))
			if a.cursorOn {
				c.FillRect(ar.X+26+adv+1, ar.Y+6, 1, 16, gfx.Hex(0x4F46E5))
			}
		} else {
			ph := "List item..."
			if inlineActive {
				ph = "Type item & press Enter..."
			}
			c.DrawSans(ar.X+26, ar.Y+5, gfx.TruncateSans(ph, 13.5, false, inMaxW), 13.5, false, gfx.Hex(0x64748B))
			if inlineActive && a.cursorOn {
				c.FillRect(ar.X+25, ar.Y+6, 1, 16, gfx.Hex(0x4F46E5))
			}
		}

		contentY += len(card.Items)*30 + 36
	} else {
		drawnH := c.DrawSansWrapped(r.X+18, contentY, r.W-36, card.Body, 13.8, false, gfx.Hex(0x334155), 3, 5)
		contentY += drawnH + 8
	}

	if card.HasRemind {
		chipR := gfx.Rect{X: r.X + 18, Y: contentY, W: 112, H: 22}
		c.FillRoundedRectAA(float64(chipR.X), float64(chipR.Y), float64(chipR.W), float64(chipR.H), 11, gfx.RGBA(0, 0, 0, 14))
		c.DrawSansCentered(chipR, "Today, 18:00", 11.5, false, gfx.Hex(0x334155))
	}

	if card.PaletteRow {
		for s, sr := range lay.swatchRects {
			scx := float64(sr.X + sr.W/2)
			scy := float64(sr.Y + sr.H/2)
			c.FillCircleAA(scx, scy, 9.5, cardColors[s])
			ring := gfx.Hex(0xCBD5E1)
			ringW := 1.1
			if s == card.ColorIdx {
				ring = gfx.Hex(0x4F46E5)
				ringW = 2.0
			}
			c.StrokeCircleAA(scx, scy, 9.5, ringW, ring)
		}
	}

	if hovered || selected || card.PaletteRow || inlineActive {
		a.drawCardActionBtn(c, lay.btnPalette, drawPaletteIcon)
		a.drawCardActionBtn(c, lay.btnRemind, drawBellIcon)
		a.drawCardActionBtn(c, lay.btnToggleLs, drawChecklistIcon)
		a.drawCardActionBtn(c, lay.btnArchive, drawArchiveIcon)
	}
}

func (a *NotesApp) drawTopPill(c *gfx.Canvas, r gfx.Rect, label string, active bool) {
	if active {
		c.FillRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 15, gfx.Hex(0xE0E7FF))
		c.DrawSansCentered(r, label, 13, true, gfx.Hex(0x3730A3))
		return
	}
	if r.Contains(a.mx, a.my) {
		c.FillRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 15, gfx.Hex(0xF1F5F9))
	}
	c.DrawSansCentered(r, label, 13, false, gfx.Hex(0x475569))
}

func (a *NotesApp) drawModeBtn(c *gfx.Canvas, r gfx.Rect, label string, active bool) {
	if active {
		c.FillRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 6, gfx.Hex(0xEEF2FF))
		c.StrokeRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 6, 1, gfx.Hex(0xC7D2FE))
		c.DrawSansCentered(r, label, 12.2, true, gfx.Hex(0x4338CA))
		return
	}
	if r.Contains(a.mx, a.my) {
		c.FillRoundedRectAA(float64(r.X), float64(r.Y), float64(r.W), float64(r.H), 6, gfx.Hex(0xF1F5F9))
	}
	c.DrawSansCentered(r, label, 12.2, false, gfx.Hex(0x64748B))
}

func (a *NotesApp) drawCardActionBtn(c *gfx.Canvas, r gfx.Rect, draw func(*gfx.Canvas, float64, float64, gfx.Color)) {
	cx := float64(r.X + r.W/2)
	cy := float64(r.Y + r.H/2)
	col := gfx.Hex(0x64748B)
	if r.Contains(a.mx, a.my) {
		c.FillCircleAA(cx, cy, 13, gfx.RGBA(0, 0, 0, 16))
		col = gfx.Hex(0x0F172A)
	}
	draw(c, cx, cy, col)
}

func drawPinIcon(c *gfx.Canvas, cx, cy float64, filled bool, col gfx.Color) {
	if filled {
		col = gfx.Hex(0x1E293B)
		c.FillRoundedRectAA(cx-4.5, cy-7, 9, 8, 1.5, col)
	} else {
		c.DrawLineAA(cx-4, cy-7, cx+4, cy-7, 1.5, col)
		c.DrawLineAA(cx-3, cy-7, cx-3, cy-1, 1.4, col)
		c.DrawLineAA(cx+3, cy-7, cx+3, cy-1, 1.4, col)
		c.DrawLineAA(cx-5.5, cy+1.5, cx+5.5, cy+1.5, 1.5, col)
		c.DrawLineAA(cx-3, cy-1, cx-5.5, cy+1.5, 1.4, col)
		c.DrawLineAA(cx+3, cy-1, cx+5.5, cy+1.5, 1.4, col)
	}
	c.DrawLineAA(cx, cy+1.5, cx, cy+7.5, 1.6, col)
}

func drawPaletteIcon(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.StrokeCircleAA(cx, cy, 7.0, 1.5, col)
	c.FillCircleAA(cx-2.8, cy-1.8, 1.3, col)
	c.FillCircleAA(cx, cy-3.2, 1.3, col)
	c.FillCircleAA(cx+2.8, cy-1.8, 1.3, col)
	c.FillCircleAA(cx+2.4, cy+2.0, 1.6, col)
}

func drawBellIcon(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.StrokeCircleAA(cx, cy-1.5, 4.4, 1.5, col)
	c.DrawLineAA(cx-5.8, cy+3.8, cx+5.8, cy+3.8, 1.5, col)
	c.FillCircleAA(cx, cy+6.0, 1.3, col)
}

func drawChecklistIcon(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.StrokeRoundedRectAA(cx-6.2, cy-6.2, 12.4, 12.4, 2.5, 1.5, col)
	c.DrawLineAA(cx-3.0, cy+0.3, cx-0.7, cy+2.6, 1.5, col)
	c.DrawLineAA(cx-0.7, cy+2.6, cx+3.4, cy-2.4, 1.5, col)
}

func drawArchiveIcon(c *gfx.Canvas, cx, cy float64, col gfx.Color) {
	c.StrokeRoundedRectAA(cx-6.2, cy-6.2, 12.4, 12.4, 2, 1.4, col)
	c.DrawLineAA(cx-6.2, cy-2.4, cx+6.2, cy-2.4, 1.3, col)
	c.DrawLineAA(cx, cy-0.2, cx, cy+4.0, 1.4, col)
	c.DrawLineAA(cx-2.4, cy+1.8, cx, cy+4.1, 1.4, col)
	c.DrawLineAA(cx+2.4, cy+1.8, cx, cy+4.1, 1.4, col)
}

func main() {
	guest.Run(&NotesApp{}, 550*time.Millisecond)
}
