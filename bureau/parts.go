package main

import (
	"path"
	"regexp"
	"strings"
)

var unusualStructure = refused("structure inhabituelle (partie textuelle ou annexe mal classée) : exportez le document en PDF depuis son application")

const msRel = "http://schemas.microsoft.com/office/2006/relationships/"

// Les rôles textuels portent le nom de la racine XML attendue.
var relationRoles = map[string]string{
	docRel + "officeDocument": "document", docRel + "header": "hdr", docRel + "footer": "ftr",
	docRel + "footnotes": "footnotes", docRel + "endnotes": "endnotes", docRel + "comments": "comments",
	docRel + "image": "image", docRel + "package": "embedded", docRel + "oleObject": "embedded",
	docRel + "control": "control", msRel + "activeXControlBinary": "control",
	docRel + "customXml": "customXml", docRel + "customXmlProps": "customXml",
	docRel + "glossaryDocument": "glossary", docRel + "font": "font", docRel + "printerSettings": "printerSettings",
	docRel + "extended-properties": "properties", docRel + "custom-properties": "properties",
	relNS + "/metadata/core-properties": "properties", relNS + "/metadata/thumbnail": "thumbnail",
	docRel + "styles": "styles", docRel + "numbering": "numbering", docRel + "settings": "settings",
	docRel + "webSettings": "webSettings", docRel + "fontTable": "fontTable", docRel + "theme": "theme",
	"http://schemas.microsoft.com/office/2007/relationships/stylesWithEffects": "stylesWithEffects",
	msRel + "vbaProject": "macro", msRel + "wordVbaData": "macro", msRel + "vbaProjectSignature": "macro",
	docRel + "chart": "chart", docRel + "vmlDrawing": "vml",
	docRel + "diagramData": "drawing", docRel + "diagramLayout": "drawing",
	docRel + "diagramQuickStyle": "drawing", docRel + "diagramColors": "drawing",
	docRel + "attachedTemplate": "template",
}

var fixedRoles = map[string]string{
	wordMain: "document", "word/footnotes.xml": "footnotes", "word/endnotes.xml": "endnotes",
	"word/comments.xml": "comments", "word/styles.xml": "styles", "word/numbering.xml": "numbering",
	"word/settings.xml": "settings", "word/websettings.xml": "webSettings", "word/fonttable.xml": "fontTable",
	"word/styleswitheffects.xml": "stylesWithEffects", "[content_types].xml": "types",
	"word/vbaproject.bin": "macro", "word/vbaprojectsignature.bin": "macro", "word/vbadata.xml": "macro",
	"word/_rels/vbaproject.bin.rels": "macro",
}

var passivePart = regexp.MustCompile(`^word/(printersettings/printersettings[0-9]*[.]bin|fonts/[^/]+[.](odttf|ttf|otf|fntdata|woff2?))$`)

const glossaryDir = "word/glossary/"

var folderRoles = map[string]string{
	"docprops/": "properties", "word/embeddings/": "embedded", "word/activex/": "control",
	"word/media/": "image", "word/charts/": "chart", glossaryDir: "glossary",
	"customxml/": "customXml", "docmetadata/": "metadata", "word/theme/": "theme",
}

var runningName = regexp.MustCompile(`^word/(header|footer)[0-9]*[.]xml$`)

func story(role string) bool {
	switch role {
	case "document", "hdr", "ftr", "footnotes", "endnotes", "comments":
		return true
	}
	return false
}

// Une seule décision par partie après lecture de toutes les relations.
// Les noms standard du texte lu par le moteur exigent une relation.
// Un autre nom XML libre dans word/ reste possible (par exemple avis.xml).
func (i *inspection) classify(name string) error {
	key := strings.ToLower(name)
	declared := i.roles[name]
	place := fixedRoles[key]
	// Les dossiers réservés sont disjoints.
	if place == "" {
		for prefix, role := range folderRoles {
			if strings.HasPrefix(key, prefix) {
				place = role
				break
			}
		}
	}
	switch {
	case strings.HasPrefix(key, "docprops/thumbnail."):
		place = "thumbnail"
	case place != "":
	case runningName.MatchString(key):
		place = "hdr"
		if strings.HasPrefix(key, "word/footer") {
			place = "ftr"
		}
	case passivePart.MatchString(key):
		place = "font"
		if strings.HasPrefix(key, "word/printersettings/") {
			place = "printerSettings"
		}
	case strings.HasSuffix(key, ".vml"):
		place = "vml"
	case anyPart(key, []string{"/drawings/", "/diagrams/"}):
		place = "drawing"
	case path.Dir(key) == "word" && path.Ext(key) == ".xml" && story(declared) && declared != "document" &&
		(declared == "comments" || !strings.HasPrefix(key, "word/comments")):
		place = declared
	}
	if declared != "" && declared != place {
		return unusualStructure
	}
	switch place {
	case "document":
		i.usedStories[name] = true
	case "embedded", "control":
		i.embedded, i.images = true, true
		i.omitted[name] = true
	case "macro":
		i.macros, i.omitted[name] = true, true
	case "properties", "thumbnail", "glossary":
		i.omitted[name] = true
	case "chart":
		return chartRefusal
	case "drawing", "vml", "image":
		i.images = true
		switch path.Ext(key) {
		case ".emf", ".wmf", ".vml":
			i.vector = true
		}
	}
	// Les relations des objets retirés restent à contrôler avant leur retrait.
	if strings.HasSuffix(key, ".rels") {
		place = "relations"
	} else if declared == "" {
		// Table des emplacements sans relation entrante.
		switch place {
		case "document", "hdr", "ftr", "footnotes", "endnotes":
			// Sans relation, impossible d'attribuer le texte au document.
			return unusualStructure
		case "styles", "numbering", "settings", "webSettings", "fontTable", "theme":
			// Nos contrôles liraient par convention une mise en forme ignorée par Word.
			return unusualStructure
		case "comments":
			// Les anciens commentaires sont retirés après confirmation de la racine XML.
			place = "legacyComments"
		case "image", "customXml", "metadata":
			// Le média ou les données annexes inutilisés ne participent pas au rendu.
			i.omitted[name] = true
		case "embedded", "control", "properties", "thumbnail", "macro":
			// Ces parties déjà retirées ne doivent pas non plus servir au diagnostic.
			place = "ignored"
		}
	}
	i.roles[name] = place
	return nil
}
