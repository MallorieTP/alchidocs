package main

import (
	"strings"
	"unicode"
)

const maxText = 16 << 20

type audit struct {
	nodes, bytes                                    int
	text                                            strings.Builder
	images, layout, comments, links, numbers, table bool
	colorWarning                                    bool
}

func off(s string) bool {
	return s == "0" || strings.EqualFold(s, "false") || strings.EqualFold(s, "off")
}

var hidden = refused("contenu masqué, affichez-le avant de réessayer")
var tracked = refused("acceptez ou refusez les modifications dans Word, puis réessayez")

func (i *inspection) measure(name, local string, a map[string]string) error {
	if a["style"] != "" {
		for style := range strings.SplitSeq(a["style"], ";") {
			property, value, _ := strings.Cut(style, ":")
			if strings.EqualFold(strings.TrimSpace(property), "visibility") && strings.EqualFold(strings.TrimSpace(value), "hidden") {
				return hidden
			}
		}
	}
	switch local {
	case "vanish", "webhidden", "specvanish":
		if !off(a["val"]) {
			return hidden
		}
	case "ins", "del", "movefrom", "moveto", "movefromrangestart", "movetorangestart", "deltext", "delinstrtext", "cellins", "celldel", "cellmerge", "numberingchange", "tblgridchange":
		return tracked
	case "tbl":
		i.table = true
	case "chart":
		return chartRefusal
	case "drawing", "pict", "blip", "object", "graphicframe", "legacydrawing", "oleobj", "oleobject", "smartart", "pic", "imagedata", "shape":
		i.images = true
	case "hdr", "ftr", "headerreference", "footerreference", "pagebreakbefore", "lastrenderedpagebreak", "gridspan", "vmerge":
		i.layout = true
	case "br":
		if a["type"] == "page" {
			i.layout = true
		}
	case "comment", "commentreference", "commentrangestart":
		i.comments = true
	}
	if strings.HasSuffix(local, "prchange") {
		return tracked
	}
	if (local == "cnvpr" || local == "docpr") && a["hidden"] != "" && !off(a["hidden"]) {
		return hidden
	}
	if i.usedStories[name] {
		switch local {
		case "sym":
			i.features.symbols = true
		case "checkbox", "checked", "checkedstate", "uncheckedstate":
			i.features.boxes = true
		case "omath", "omathpara":
			i.features.math = true
		case "nobreakhyphen", "softhyphen":
			i.features.hyphens = true
		case "ptab":
			i.features.tabs = true
		case "ffdata", "ddlist", "dropdownlist", "combobox", "textinput", "listitem", "sdtpr":
			i.features.controls = true
		case "ruby":
			i.features.ruby = true
		case "daylong", "dayshort", "monthlong", "monthshort", "yearlong", "yearshort":
			i.features.datesInText = true
		case "fallback":
			i.features.fallback = true
		case "p", "tc":
			i.text.WriteByte('\n')
		case "tab", "br", "cr", "footnotereference", "endnotereference":
			i.text.WriteByte(' ')
		}
	}
	return nil
}

func (i *inspection) characters(name, local, text string) error {
	if local == "instrText" {
		code := strings.ToUpper(strings.TrimSpace(text))
		if anyPart(code, []string{"HYPERLINK", "INCLUDETEXT", "INCLUDEPICTURE"}) {
			i.links = true
		}
	}
	if local != "t" && local != "v" {
		return nil
	}
	i.bytes += len(text)
	if i.bytes > maxText {
		return limit("texte supérieur à 16 Mio")
	}
	if local == "t" && i.usedStories[name] {
		i.text.WriteString(text)
		for _, r := range text {
			if unicode.IsDigit(r) {
				i.numbers = true
			}
			if strings.ContainsRune("☐☑☒✅✓✔✗✘", r) {
				i.features.boxes = true
			}
			if unicode.IsPunct(r) {
				i.features.punctuation = true
			}
			if unicode.IsSymbol(r) || unicode.In(r, unicode.Co, unicode.No) {
				i.features.characters = true
			}
		}
	}
	return nil
}
