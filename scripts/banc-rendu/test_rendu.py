import contextlib
import io
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch
from xml.etree import ElementTree as ET
from zipfile import ZipFile

import banc
import documents

W = '{'+documents.W+'}'
STYLES = set('Normal Heading1 Heading2 ListParagraph TableGrid Header Footer '
             'FootnoteText FootnoteReference Caption'.split())


class Rendu(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)

    def test_styles(self):
        for path in documents.generate(self.root):
            with ZipFile(path) as z:
                self.assertIn('word/styles.xml', z.namelist(), path.stem)
                styles = ET.fromstring(z.read('word/styles.xml'))
                defaults = styles.find(W+'docDefaults')
                self.assertEqual(defaults.find('.//'+W+'rFonts').get(W+'ascii'), 'Calibri')
                self.assertEqual(defaults.find('.//'+W+'sz').get(W+'val'), '22')
                spacing = defaults.find('.//'+W+'spacing')
                self.assertEqual((spacing.get(W+'after'), spacing.get(W+'line')), ('160', '259'))
                self.assertTrue(STYLES <= {s.get(W+'styleId') for s in styles.findall(W+'style')})

    def test_corpus_complet(self):
        docs = {p.stem: p for p in documents.generate(self.root, documents.complete)}
        self.assertEqual(len(docs), 19)
        self.assertTrue({'lettre', 'mot-long', 'times', 'titre-lie', 'sans-styles'} <= docs.keys())
        used = set()
        for name, path in docs.items():
            with ZipFile(path) as z:
                links = ET.fromstring(z.read('word/_rels/document.xml.rels'))
                targets = {link.get('Target') for link in links}
                self.assertEqual('styles.xml' in targets, name != 'sans-styles')
                self.assertIn('settings.xml', targets)
                mode = ET.fromstring(z.read('word/settings.xml')).find('.//'+W+'compatSetting')
                self.assertEqual((mode.get(W+'name'), mode.get(W+'val')), ('compatibilityMode', '15'))
                self.assertIn('docProps/app.xml', {r.get('Target') for r in ET.fromstring(z.read('_rels/.rels'))})
                types = {t.get('PartName') for t in ET.fromstring(z.read('[Content_Types].xml'))}
                for part in ('docProps/app.xml', 'word/settings.xml', 'word/styles.xml'):
                    expected = name != 'sans-styles' or part != 'word/styles.xml'
                    self.assertEqual('/'+part in types, expected)
                    self.assertEqual(part in z.namelist(), expected)
                for part in z.namelist():
                    if part.endswith('.png'):
                        continue
                    for node in ET.fromstring(z.read(part)).iter():
                        if node.tag in (W+'pStyle', W+'tblStyle', W+'rStyle'):
                            self.assertNotEqual(name, 'sans-styles')
                            used.add(node.get(W+'val'))
                body = ET.fromstring(z.read('word/document.xml'))
                if name == 'lettre':
                    self.assertIn("La responsable de l'association", ''.join(body.itertext()))
                    self.assertIsNotNone(body.find('.//'+W+'headerReference'))
                    self.assertIsNone(body.find('.//'+W+'footerReference'))
                if name == 'times':
                    self.assertEqual(body.find('.//'+W+'spacing').get(W+'line'), '360')
                    self.assertEqual(body.find('.//'+W+'rFonts').get(W+'ascii'), 'Times New Roman')
                    self.assertEqual(body.find('.//'+W+'sz').get(W+'val'), '24')
        self.assertEqual(used, STYLES)

    def test_bilan_affiche(self):
        source = self.root/'entree'
        source.mkdir()
        for i in range(4):
            (source/f'témoin{i}.docx').write_bytes(b'')
        responses = [(1, b'{"skipped":[{}],"made":[]}'), (2, b''), (0, b'{"made":[{}]}')]

        def run(args, **kwargs):
            code, data = responses.pop(0)
            if not code:
                (Path(args[5])/'document.pdf').touch()
            return subprocess.CompletedProcess(args, code, data)

        output = io.StringIO()
        with patch.object(banc, 'traces', side_effect=[ValueError('témoin')]+[(1, [])]*3), \
                patch.object(banc.sp, 'run', run), patch.object(banc, 'extract', return_value=['témoin']), \
                contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
            banc.private(self.root, None, source)
        data = json.loads(output.getvalue())
        self.assertEqual(data['mesurés'], 1)
        self.assertEqual(data['refus'], 1)
        self.assertEqual(data['lecture'], 1)
        self.assertEqual(data['incidents'], 1)
        self.assertEqual(data['erreurs'], 3)
        self.assertNotIn('témoin', output.getvalue())
        self.assertNotIn(str(source), output.getvalue())

    def test_situations_limites(self):
        for path in documents.generate(self.root, documents.complete):
            with ZipFile(path) as z:
                body = ET.fromstring(z.read('word/document.xml'))
                if path.stem in ('times', 'sans-styles'):
                    self.assertIsNotNone(body.find('.//'+W+'br'), path.stem)
                if path.stem == 'mot-long':
                    self.assertIsNotNone(body.find('.//'+W+'tblHeader'))
                    widths = [int(c.get(W+'w')) for c in body.iter(W+'gridCol')]
                    self.assertLessEqual(widths[1], 1800)
                    self.assertEqual(sum(widths), 9000)
                    self.assertIn('Électroencéphalographe', ''.join(body.itertext()))
                if path.stem == 'titre-lie':
                    styles = ET.fromstring(z.read('word/styles.xml'))
                    title = styles.find(f"{W}style[@{W}styleId='Heading1']")
                    self.assertIsNotNone(title.find('.//'+W+'keepNext'))
                    self.assertIsNone(body.find('.//'+W+'br'))
                    paragraphs = list(body.iter(W+'p'))
                    self.assertEqual(paragraphs[-2].find('.//'+W+'pStyle').get(W+'val'), 'Heading1')
                    self.assertTrue(''.join(paragraphs[-1].itertext()))
