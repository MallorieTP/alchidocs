package ui

// Les dimensions de référence sont en pixels à 100 % (96 points par pouce).
type density int32

func (dpi density) px(value int32) int32 {
	return (value*int32(dpi) + 48) / 96
}

type position struct{ x, y, w, h int32 }

type rowLayout struct{ name, field, change position }

type formLayout struct {
	width, height                                      int32
	modeName, mode, note                               position
	rows                                               [4]rowLayout
	report, line, warnings, group, ocr, convert, close position
}

// Les mesures de la police sont déjà en pixels de l'écran cible.
type formMetrics struct {
	dpi                  density
	text, label, button  int32
	note, line, warnings int32
	report               bool
}

const fieldWidth, fieldBorder = 300, 12

func (m formMetrics) contentWidth() int32 {
	return m.label + m.dpi.px(12) + m.dpi.px(fieldWidth) + m.dpi.px(8) + m.button + m.dpi.px(24)
}

func layoutForm(m formMetrics, available int32) formLayout {
	l := arrangeForm(m, 20, 8, 14)
	if available > 0 && l.height > available {
		return arrangeForm(m, 12, 5, 10)
	}
	return l
}

func arrangeForm(m formMetrics, verticalMargin, spacing, padding int32) formLayout {
	px := m.dpi.px
	margin, gap := px(20), px(spacing)
	content := m.contentWidth()
	left := margin + m.label + px(12)
	right := margin + content
	button := m.text + px(padding)
	field := m.text + px(6)
	var l formLayout
	l.width = content + 2*margin
	y := px(verticalMargin)
	l.modeName = position{margin, y + px(3), m.label, m.text}
	l.mode = position{left, y, right - left, m.text + px(10)}
	y += l.mode.h + gap
	l.note = position{margin, y, content, m.note}
	y += m.note + 2*gap
	for i := range l.rows {
		l.rows[i] = rowLayout{
			name:   position{margin, y + (button-m.text)/2, m.label, m.text},
			field:  position{left, y + (button-field)/2, px(fieldWidth), field},
			change: position{left + px(fieldWidth) + px(8), y, m.button + px(24), button},
		}
		y += button + gap
	}
	y += gap
	if m.report {
		l.report = position{margin, y, content, m.text}
		y += m.text + gap
	}
	l.line = position{margin, y, content, m.line}
	y += m.line + gap
	if m.warnings > 0 {
		l.warnings = position{margin, y, content, m.warnings}
		y += m.warnings + gap
	}
	l.group = position{margin, y, content, m.text + px(6)}
	y += l.group.h + gap
	l.ocr = position{margin, y, content, l.group.h}
	y += l.ocr.h + px(verticalMargin)
	l.close = position{right - px(96), y, px(96), button}
	l.convert = position{l.close.x - gap - px(128), y, px(128), button}
	l.height = y + button + px(verticalMargin)
	return l
}

type progressLayout struct {
	width, height  int32
	line, patience position
}

func layoutProgress(dpi density, text, width int32) progressLayout {
	margin, gap := dpi.px(20), dpi.px(8)
	content := max(dpi.px(300), width+dpi.px(8))
	return progressLayout{
		width: content + 2*margin, height: 2*margin + 2*text + gap,
		line:     position{margin, margin, content, text},
		patience: position{margin, margin + text + gap, content, text},
	}
}
