package run

import (
	"context"
	"errors"
	"fmt"
	"unicode"

	"alchidocs/internal/imgload"
	"alchidocs/internal/ocr"
	"alchidocs/internal/pdfout"
)

type Reading struct {
	Preserved    int    `json:"preserved"`
	Partial      int    `json:"partial"`
	Unsearchable int    `json:"unsearchable"`
	Read         int    `json:"read"`
	Empty        int    `json:"empty"`
	InsertFailed int    `json:"insert_failed"` // Parmi les échecs.
	Failed       int    `json:"failed"`
	Skipped      int    `json:"skipped"`
	Replaced     int    `json:"replaced"`
	Notice       string `json:"notice"`
	Reason       string `json:"reason,omitempty"`
}

func (s *Reading) setNotice() {
	s.Preserved = s.Read - s.Partial
	s.Notice = "Aucun texte ajouté."
	if s.Read > 0 {
		s.Notice = ocr.Hint
	}
}

// Add résume les PDF effectivement publiés pour le bilan de la fenêtre.
func (s *Reading) Add(other *Reading) {
	s.Partial += other.Partial
	s.Unsearchable += other.Unsearchable
	s.Read += other.Read
	s.Empty += other.Empty
	s.Failed += other.Failed
	s.InsertFailed += other.InsertFailed
	s.Skipped += other.Skipped
	s.Replaced += other.Replaced
	s.setNotice()
}

func (s *Reading) String() string {
	if s == nil {
		return ""
	}
	text := fmt.Sprintf("%s Pages lues : %d, sans texte : %d, en échec : %d, non traitées : %d.", s.Notice, s.Read, s.Empty, s.Failed, s.Skipped)
	text += fmt.Sprintf(" Texte conservé intégralement : %d, en partie remplacé : %d, sans texte utilisable : %d.", s.Preserved, s.Partial, s.Unsearchable)
	if s.InsertFailed > 0 {
		text += fmt.Sprintf(" Pages en échec lors de l’ajout du texte : %d.", s.InsertFailed)
	}
	if s.Replaced > 0 {
		text += fmt.Sprintf(" Caractères non représentables : %d.", s.Replaced)
	}
	if s.Reason != "" {
		text += " Dernier problème : " + s.Reason + "."
	}
	return text
}

type pageReader interface {
	Read(context.Context, imgload.Page) (ocr.Result, error)
	Stopped() bool
}

func (r *Result) recognize(ctx context.Context, b pageReader, sources []pdfout.Source) *Reading {
	if b == nil {
		return nil
	}
	total := 0
	for _, src := range sources {
		total += len(src.Pages)
	}
	if total == 0 {
		return nil
	}
	s := &Reading{Skipped: total}
	remaining, bytesLeft := 100000, 8<<20
	for i, src := range sources {
		for _, p := range src.Pages {
			switch {
			case ctx.Err() != nil:
				s.Reason = "lecture interrompue"
				return s
			case b.Stopped():
				s.Reason = "lecture désactivée"
				return s
			case remaining == 0 || bytesLeft == 0:
				s.Reason = "limite de texte atteinte pour ce document"
				return s
			}
			result, err := b.Read(ctx, p)
			if ctx.Err() != nil {
				s.Reason = "lecture interrompue"
				return s
			}
			size := 0
			for _, word := range result.Words {
				size += len(word.Text)
			}
			switch {
			case err != nil:
				s.Failed++
				s.Reason = err.Error()
				result = ocr.Result{}
				if errors.Is(err, ocr.Unavailable) {
					r.Warnings = append(r.Warnings, ocr.Unavailable.Error()+". La lecture est suspendue pour le reste du lot.")
				} else if b.Stopped() {
					r.Warnings = append(r.Warnings, "Trois échecs consécutifs de lecture. La reconnaissance de texte est désactivée pour le reste du lot.")
				}
			case len(result.Words) == 0:
				s.Empty++
			case len(result.Words) > remaining || size > bytesLeft:
				s.Reason = "limite de texte atteinte pour ce document"
				return s
			default:
				useful := false
				replaced := 0
				remaining -= len(result.Words)
				bytesLeft -= size
				for _, word := range result.Words {
					for _, ch := range word.Text {
						if _, ok := ocr.WinAnsi(ch); !ok {
							replaced++
						} else if !unicode.IsSpace(ch) && unicode.IsGraphic(ch) {
							useful = true
						}
					}
				}
				if !useful {
					s.Unsearchable++
					result = ocr.Result{}
				} else {
					s.Read++
					if replaced > 0 {
						s.Partial++
					}
				}
				s.Replaced += replaced
			}
			s.Skipped--
			sources[i].Text = append(sources[i].Text, result)
		}
	}
	return s
}
