import contextlib
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
from zipfile import ZipFile

import banc


class Banc(unittest.TestCase):
    def test_positions(self):
        a = [[('un', 0, 0), ('deux', 1, 2)], [('trois', 0, 0)]]
        b = [[('un', 3, 4)], [('deux', 1, 2), ('autre', 0, 0)]]
        result = banc.compare(a, b)
        self.assertEqual(result['absents'], ['trois'])
        self.assertEqual(result['ajoutés'], ['autre'])
        self.assertEqual(result['pages'], [[1, 1], [1, 2], [2, None]])
        self.assertEqual(result['positions_mm'], [5, 5, 5])
        self.assertEqual(banc.compare(a, [])['positions_mm'], None)

    def test_changement_page(self):
        a = [[('un', 0, 0), ('deux', 1, 2)]]
        b = [[('un', 3, 4)], [('deux', 1, 2)]]
        self.assertEqual(banc.compare(a, b)['toutes_positions_mm'], [2.5, 5, 5])

    def test_ordre(self):
        a = [[('un', 0, 0), ('deux', 1, 2)]]
        self.assertTrue(banc.compare(a, [a[0][::-1]])['hors_ordre'])
        self.assertFalse(banc.compare(a, a)['hors_ordre'])

    def test_classes(self):
        pages = ['a b', 'a c', '', '', 'fin']
        self.assertEqual(banc.locate(pages, [(2, ['a', 'c']), (3, ['a', 'c']),
                                             (2, ['fin']), (3, ['a']), (5, [])]),
                         [1, 1, 1, 2])

    def test_contexte_contradictoire(self):
        start = [(2, ['Le', 'plan', 'du', 'jardin.'])]
        for pages in (['Le plan1 du jardin.', 'Le plan de la ville.'],
                      ['Atelier', 'Le plan du parc.']):
            with self.subTest(pages=pages):
                self.assertEqual(banc.locate(pages, start), [0, 0, 0, 1])

    def test_traits_separes(self):
        from lecture import joined
        for lines in ([[100, 10, 10, .5], [10, 10.05, 10, .5]],
                      [[10, 100, .5, 10], [10.05, 10, .5, 10]]):
            with self.subTest(lines=lines):
                self.assertEqual(joined(lines), lines)

    def test_confidentialite(self):
        secret = 'MotTemoinÉcole'
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root/secret
            source.mkdir()

            def doc(name, software, body, pages=2):
                with ZipFile(source/(name+'.docx'), 'w') as z:
                    z.writestr('docProps/app.xml', f'<Properties><Application>{software}</Application>'
                               f'<Pages>{pages}</Pages></Properties>')
                    z.writestr('word/document.xml', f'<w:document xmlns:w="{banc.W}"><w:body>'
                               f'<w:p><w:r>{body}</w:r></w:p></w:body></w:document>')

            body = f'<w:t>Début</w:t><w:lastRenderedPageBreak/><w:t>{secret[:4]}</w:t><w:t>{secret[4:]}</w:t>'
            doc(secret, 'Microsoft Office Word', body)
            doc('ancien', 'LibreOffice', body)
            doc('vide', 'Microsoft Word', '', 0)
            doc('erreur', 'Microsoft Word', body)
            (source/'abime.docx').write_bytes(b'')

            def convert(exe, path, folder):
                pdf = folder/'essai.pdf'
                pdf.write_bytes(secret.encode())
                if path.stem == 'erreur':
                    raise ValueError(secret)
                return pdf

            output = io.StringIO()
            with patch.object(banc, 'convert', convert), patch.object(
                    banc, 'extract', return_value=['Début', secret]), \
                    contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
                result = banc.private(root, None, source)
            self.assertEqual(result, {'documents': 5, 'anciens': 1, 'sans_traces': 1,
                                      'erreurs': 2, 'pages': [1, 0, 0, 0],
                                      'débuts': [1, 0, 0, 0]})
            self.assertNotIn(secret, output.getvalue())
            self.assertNotIn(str(root), output.getvalue())
            self.assertEqual(list(root.iterdir()), [source])
            self.assertEqual(len(list(source.iterdir())), 5)

    def test_erreur_argument(self):
        p = subprocess.run([sys.executable, '-s', '-B', banc.__file__, '--traces', 'MotTemoinInexistant'],
                           capture_output=True)
        self.assertNotEqual(p.returncode, 0)
        self.assertNotIn(b'MotTemoin', p.stdout+p.stderr)
        self.assertNotIn(b'Traceback', p.stderr)

    def test_corpus(self):
        import documents
        from xml.etree import ElementTree as ET
        with tempfile.TemporaryDirectory() as temp:
            docs = list(documents.generate(Path(temp)))
            self.assertEqual(len(set(docs)), 14)
            for path in docs:
                with ZipFile(path) as z:
                    for part in z.namelist():
                        if not part.endswith('.png'):
                            ET.fromstring(z.read(part))

    def test_nom_intermediaire(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp)/'MotTemoin.docx'
            path.write_bytes(b'document')
            calls = []

            def run(args, **kwargs):
                calls.append(str(args))
                (Path(args[5])/'document.pdf').write_bytes(b'PDF')
                return subprocess.CompletedProcess(args, 1, b'{"made":[{}]}')

            with patch.object(banc.sp, 'run', run):
                banc.convert(None, path, Path(temp), anonymous=True)
            self.assertNotIn(path.stem, calls[0])
            self.assertEqual(list(Path(temp).glob('*.docx')), [path])

    def test_traits(self):
        from lecture import joined
        self.assertEqual(joined([[10, 5, 20, .5], [30, 5, 10, .5], [15, 5, 25, .5],
                                 [40, 5, .5, 10], [40, 15, .5, 10]]),
                         [[10, 5, 30, .5], [40, 5, .5, 20]])

    def test_traces_partielles(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp)/'traces.docx'
            with ZipFile(path, 'w') as z:
                z.writestr('word/document.xml', f'<w:document xmlns:w="{banc.W}"><w:body>'
                           '<w:p><w:r><w:lastRenderedPageBreak/><w:t>École</w:t></w:r></w:p>'
                           '<w:p><w:r><w:t>Suite</w:t></w:r></w:p></w:body></w:document>')
            self.assertEqual(banc.traces(path), (0, [(2, ['École', 'Suite'])]))
            self.assertEqual(banc.distance(0, 3), 3)


class MesuresPrivees(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.source = self.root/'entree'
        self.source.mkdir()
        self.path = self.source/'temoin.docx'

    def document(self, count=2, software='Microsoft Word'):
        with ZipFile(self.path, 'w') as z:
            z.writestr('docProps/app.xml', f'<Properties><Application>{software}</Application>'
                       f'<Pages>{count}</Pages></Properties>')
            z.writestr('word/document.xml', f'<w:document xmlns:w="{banc.W}"><w:body>'
                       '<w:p><w:r><w:t>Atelier</w:t><w:br w:type="page"/><w:t>Stock</w:t>'
                       '<w:lastRenderedPageBreak/><w:t>Inventaire</w:t></w:r></w:p>'
                       '</w:body></w:document>')

    def bilan(self, run):
        output = io.StringIO()
        with patch.object(banc.sp, 'run', run), patch.object(
                banc, 'extract', return_value=['Atelier Stock', 'Inventaire']), \
                contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
            banc.private(self.root, None, self.source)
        self.assertEqual(list(self.root.iterdir()), [self.source])
        self.assertNotIn(str(self.root), output.getvalue())
        self.assertNotIn(self.path.name, output.getvalue())
        self.assertNotIn('Inventaire', output.getvalue())
        return json.loads(output.getvalue())

    def conversion(self, args, **kwargs):
        (Path(args[5])/'document.pdf').touch()
        return subprocess.CompletedProcess(args, 0, b'{"made":[{}]}')

    def test_copie_unique(self):
        self.document()
        original = self.path.read_bytes()
        read = banc.traces
        inputs = []
        converted = []

        def traces(path):
            inputs.append(path)
            ref = read(path)
            self.path.write_bytes(b'Autre version')
            return ref

        def run(args, **kwargs):
            path = Path(args[3])
            inputs.append(path)
            converted.append(path.read_bytes() == original)
            return self.conversion(args)

        with patch.object(banc, 'traces', traces):
            data = self.bilan(run)
        self.assertEqual(converted, [True])
        self.assertEqual(data['pages'], [1, 0, 0, 0])
        self.assertEqual(inputs[0], inputs[1])
        self.assertEqual(inputs[0].name, 'document.docx')

    def test_nettoyage_conversion_interrompue(self):
        self.document()
        folder = self.root/'sortie'
        folder.mkdir()
        with patch.object(banc.sp, 'run', side_effect=OSError), self.assertRaises(OSError):
            banc.convert(None, self.path, folder, anonymous=True)
        self.assertEqual(list(folder.iterdir()), [])
        self.assertTrue(self.path.is_file())

    def test_copie_disparue(self):
        self.document()
        read = banc.traces

        def traces(path):
            ref = read(path)
            path.unlink()
            return ref

        with patch.object(banc, 'traces', traces):
            data = self.bilan(self.conversion)
        self.assertEqual(data['mesurés'], 0)
        self.assertEqual(data['lecture'], 1)

    def test_nombre_de_reperes_incompatible(self):
        for count in (1, 3):
            with self.subTest(count=count):
                self.document(count)
                data = self.bilan(self.conversion)
                self.assertEqual(data['pages'], [0, 1, 0, 0])
                self.assertEqual(data['débuts'], [0, 0, 0, 1])

    def test_word_mac(self):
        self.document(software='Microsoft Macintosh Word')
        self.assertEqual(banc.traces(self.path), (2, [(2, ['Inventaire'])]))

    def test_erreurs_de_fichier(self):
        self.document()
        for reason, category in [('PDF non écrit', 'incidents'), ('fichier illisible', 'lecture'),
                                 ('fichier indisponible (ouvert dans un autre programme ?)', 'lecture')]:
            with self.subTest(reason=reason):
                skipped = {'file': str(self.path), 'reason': reason}
                report = json.dumps({'skipped': [skipped], 'warnings': ['Inventaire']}).encode()

                def run(args, **kwargs):
                    return subprocess.CompletedProcess(args, 1, report)

                data = self.bilan(run)
                self.assertEqual(data[category], 1)
                self.assertEqual(data['refus'], 0)
                self.assertEqual(data['erreurs'], 1)
                self.assertNotIn(reason, json.dumps(data, ensure_ascii=False))

    def test_nettoyage_hors_depot_apres_erreur(self):
        roots = []

        def build(root, private_mode):
            roots.append(root)
            (root/'document.docx').touch()
            raise OSError('Inventaire')

        output = io.StringIO()
        with patch.object(banc, 'configure'), patch.object(banc, 'build', build), \
                patch.object(banc.shutil, 'which', return_value='pdftotext'), \
                contextlib.redirect_stdout(output):
            self.assertEqual(banc.main(['--traces', str(self.source)]), 2)
        self.assertEqual(json.loads(output.getvalue()), {'erreurs': 1})
        self.assertEqual(len(roots), 1)
        self.assertFalse(roots[0].exists())
        self.assertEqual(roots[0].parent, Path(tempfile.gettempdir()).resolve())
        self.assertNotIn(banc.HERE.parents[1], roots[0].parents)


def check_private(root, exe):
    """Exercer les deux exécutables avec un repère artificiel, sans ouvrir de document privé."""
    import documents
    secret = 'MotTemoinEcole'
    with tempfile.TemporaryDirectory(dir=root) as temp:
        folder = Path(temp)
        source = folder/'entree'
        source.mkdir()
        path = source/(secret+'.docx')
        body = documents.p('Atelier', extra='<w:br w:type="page"/><w:lastRenderedPageBreak/>'
                           f'<w:t>{secret}</w:t>')
        documents.write(path, body, {}, documents.section())
        with ZipFile(path, 'a') as z:
            z.writestr('docProps/app.xml', '<Properties><Application>Microsoft Word</Application>'
                       '<Pages>2</Pages></Properties>')
        output = io.StringIO()
        with contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
            result = banc.private(folder, exe, source)
        if secret in output.getvalue() or str(source) in output.getvalue():
            raise ValueError('Sortie indiscrète.')
        if list(folder.iterdir()) != [source] or list(source.iterdir()) != [path]:
            raise ValueError('Fichier intermédiaire conservé.')
        if result['pages'] != [1, 0, 0, 0] or result['débuts'] != [1, 0, 0, 0]:
            raise ValueError('Repère non retrouvé.')
        print(output.getvalue().strip())


if __name__ == '__main__':
    with banc.workspace() as temp:
        root = Path(temp)
        banc.configure(root)
        check_private(root, banc.build(root, True))
