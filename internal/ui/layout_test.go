package ui

import "testing"

func TestEchelle(t *testing.T) {
	for _, c := range []struct {
		dpi         density
		margin, odd int32
	}{{96, 20, 17}, {120, 25, 21}, {144, 30, 26}, {192, 40, 34}} {
		if c.dpi.px(20) != c.margin || c.dpi.px(17) != c.odd || c.dpi.px(0) != 0 {
			t.Errorf("L'arrondi est incorrect à %d ppp.", c.dpi)
		}
	}
}

func checkPositions(t *testing.T, dpi density, w, h int32, controls []position) {
	t.Helper()
	for i, a := range controls {
		if a.w <= 0 || a.h <= 0 || a.x < 0 || a.y < 0 || a.x+a.w > w || a.y+a.h > h {
			t.Errorf("À %d ppp, le contrôle %d (%+v) sort du cadre de %d × %d.", dpi, i, a, w, h)
		}
		for j, b := range controls[:i] {
			if a.x < b.x+b.w && b.x < a.x+a.w && a.y < b.y+b.h && b.y < a.y+a.h {
				t.Errorf("À %d ppp, les contrôles %d et %d se chevauchent (%+v et %+v).", dpi, i, j, a, b)
			}
		}
	}
}

func TestDisposition(t *testing.T) {
	for _, dpi := range []density{96, 120, 144, 192} {
		for _, report := range []bool{false, true} {
			for _, lines := range []int32{0, 1, 5, 10} {
				m := formMetrics{
					dpi: dpi, text: dpi.px(18), label: dpi.px(130), button: dpi.px(214),
					note: dpi.px(54), line: dpi.px(36), warnings: dpi.px(lines * 18), report: report,
				}
				l := layoutForm(m, 0)
				controls := []position{l.modeName, l.mode, l.note, l.line, l.group, l.ocr, l.convert, l.close}
				for _, r := range l.rows {
					controls = append(controls, r.name, r.field, r.change)
					if r.name.x != l.modeName.x || r.field.x != l.mode.x || r.change.x+r.change.w != l.close.x+l.close.w {
						t.Errorf("Les colonnes ne sont pas alignées à %d ppp.", dpi)
					}
				}
				if report {
					controls = append(controls, l.report)
				}
				if lines > 0 {
					controls = append(controls, l.warnings)
				}
				if l.warnings.h != m.warnings || l.convert.w <= l.close.w || l.height-l.close.y-l.close.h != dpi.px(20) {
					t.Errorf("La hauteur ou la largeur est incorrecte à %d ppp.", dpi)
				}
				checkPositions(t, dpi, l.width, l.height, controls)
			}
		}
		for _, width := range []int32{200, 420} {
			l := layoutProgress(dpi, dpi.px(18), dpi.px(width))
			checkPositions(t, dpi, l.width, l.height, []position{l.line, l.patience})
			if l.line.w < dpi.px(width) || l.line.x != dpi.px(20) || l.height-l.patience.y-l.patience.h != l.line.x {
				t.Errorf("La ligne d'avancement ou les marges sont trop petites à %d ppp.", dpi)
			}
		}
	}
}

func TestDispositionHauteurReduite(t *testing.T) {
	m := formMetrics{
		dpi: 192, text: 34, label: 246, button: 392, note: 68,
		line: 68, warnings: 160, report: true,
	}
	const available = 960
	standard, compact := layoutForm(m, 0), layoutForm(m, available)
	if standard.height <= available || compact.height > available || compact.warnings.h != m.warnings || compact.line.h != m.line {
		t.Fatalf("Le contenu ne tient pas dans %d pixels. Les hauteurs obtenues sont %d et %d.", available, standard.height, compact.height)
	}
	controls := []position{compact.modeName, compact.mode, compact.note, compact.report, compact.line, compact.warnings, compact.group, compact.ocr, compact.convert, compact.close}
	for _, row := range compact.rows {
		controls = append(controls, row.name, row.field, row.change)
	}
	checkPositions(t, m.dpi, compact.width, compact.height, controls)
}
