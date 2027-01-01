"""Mesurer la pagination de Word ou comparer deux rendus de documents fictifs."""
from collections import Counter, defaultdict, deque
from contextlib import ExitStack
from difflib import SequenceMatcher
import json
import math
import os
from pathlib import Path
import shutil
import statistics
import subprocess as sp
import sys
import tempfile
import unicodedata
from xml.etree import ElementTree as ET
from zipfile import ZipFile

from documents import complete, generate, W

HERE = Path(__file__).resolve().parent
OFFICE = Path(r'C:\Program Files\LibreOffice\program')


def workspace():
    base = Path(tempfile.gettempdir()).resolve()
    if base.is_relative_to(HERE.parents[1]) or shutil.disk_usage(base).free < 2**30:
        raise ValueError
    return tempfile.TemporaryDirectory(prefix='banc-rendu-', dir=base)


def configure(root):
    os.environ.update(TEMP=str(root), TMP=str(root), LOCALAPPDATA=str(root), APPDATA=str(root),
                      GOTMPDIR=str(root), GOCACHE=str(root/'cache'), GOFLAGS='-mod=readonly',
                      CGO_ENABLED='0', GOENV='off', GOTOOLCHAIN='local', GOPROXY='off', GOSUMDB='off')


def build(root, private_mode):
    cmd = ['go', 'build', '-p', '1', '-tags', 'noasm purego', '-buildvcs=false', '-trimpath']
    flags = '-s -w -buildid= -H=windowsgui -X alchidocs/internal/cli.Version=0.4.2-bureau-experimental'
    exe = root/'alchidocs-bureau.exe'
    sp.run([*cmd, '-ldflags', flags, '-o', exe, '.'], cwd='bureau', check=True, capture_output=True)
    if not private_mode:
        sp.run([*cmd, '-o', root/'formats.exe', HERE/'formats.go'], cwd='bureau', check=True,
               capture_output=True)
    return exe


class Refusal(Exception):
    """Le convertisseur a explicitement écarté le document."""


class ReadError(Exception):
    """Le convertisseur n’a pas pu lire le fichier."""


def private_copy(path, source):
    if path.stat().st_size > 20 << 20:
        raise ValueError
    alias = source/'document.docx'
    shutil.copyfile(path, alias)
    return alias


def convert(exe, path, folder, anonymous=True):
    with ExitStack() as stack:
        if anonymous:
            # Réutiliser la copie des traces ou en créer une pour une conversion isolée.
            alias = folder/'entree'/'document.docx'
            if not alias.parent.exists():
                source = stack.enter_context(tempfile.TemporaryDirectory(dir=folder))
                alias = private_copy(path, Path(source))
            elif not alias.is_file():
                raise ReadError
            path = alias

        result = sp.run([exe, '--bureau', '--in', path, '--out', folder, '--json'],
                        capture_output=True, timeout=120)
    report = json.loads(result.stdout)
    files = list(folder.glob('*.pdf'))
    if result.returncode == 1 and report.get('skipped') and not report.get('made') and not files:
        reasons = [item.get('reason', '') for item in report['skipped']]
        if 'PDF non écrit' in reasons:
            raise ValueError
        if any(reason.startswith(('fichier indisponible', 'fichier illisible')) for reason in reasons):
            raise ReadError
        raise Refusal
    if (result.returncode not in (0, 1) or len(report.get('made') or []) != 1
            or report.get('skipped') or len(files) != 1):
        raise ValueError('Conversion refusée ou incomplète.')
    return files[0]


def reference(root, path, folder):
    profile = (root/('profil-'+path.stem)).as_uri()
    sp.run([OFFICE/'soffice.exe', '-env:UserInstallation='+profile, '--headless',
            '--norestore', '--convert-to', 'pdf', '--outdir', folder, path],
           stdout=sp.DEVNULL, stderr=sp.DEVNULL, check=True, timeout=120)
    pdf = folder/(path.stem+'.pdf')
    if not pdf.is_file():
        raise ValueError('LibreOffice n’a pas produit le PDF.')
    return pdf


def extract(pdf):
    data = sp.run(['pdftotext', '-layout', '-enc', 'UTF-8', pdf, '-'],
                  check=True, capture_output=True, timeout=120).stdout
    pages = data.decode('utf-8-sig').split('\f')
    if not pages[-1].strip():
        pages.pop()
    if not pages:
        raise ValueError
    return pages


def tokens(text):
    return unicodedata.normalize('NFC', text).split()


def traces(path):
    def read(name):
        if z.getinfo(name).file_size > 16 << 20:
            raise ValueError
        return ET.fromstring(z.read(name))

    if path.stat().st_size > 20 << 20:
        raise ValueError
    with ZipFile(path) as z:
        count = 0
        if 'docProps/app.xml' in z.namelist():
            app = read('docProps/app.xml')
            software = app.findtext('{*}Application', '').strip().casefold()
            if software and software not in ('microsoft word', 'microsoft office word', 'microsoft macintosh word'):
                return 'anciens'
            value = app.findtext('{*}Pages', '').strip()
            count = int(value) if value.isdecimal() else 0
        doc = read('word/document.xml')
    # Les changements de style découpent parfois un seul mot en plusieurs fragments.
    pieces = []
    for node in doc.iter():
        if not node.tag.startswith(('{'+W+'}', '{http://purl.oclc.org/ooxml/wordprocessingml/main}')):
            continue
        kind = node.tag.rsplit('}', 1)[-1]
        if kind == 't':
            pieces.append(node.text or '')
        elif kind == 'lastRenderedPageBreak':
            pieces.append('\f')
        elif kind in ('p', 'tab', 'br', 'cr'):
            pieces.append(' ')
    segments = ''.join(pieces).split('\f')
    if not count and len(segments) == 1:
        return 'sans_traces'
    numbered = not count or count == len(segments)
    return count, [(i if numbered else None, tokens(s)[:8]) for i, s in enumerate(segments[1:], 2)]


def distance(expected, actual):
    return min(abs(expected-actual), 2) if expected and actual else 3


def locate(pages, starts):
    # N'attribuer une page que si le début et son contexte la désignent sans ambiguïté.
    candidates = defaultdict(list)
    words = []
    wanted = {s[0] for _, s in starts if s}
    for page, text in enumerate(pages, 1):
        for word in tokens(text):
            if word in wanted:
                candidates[word].append((len(words), page))
            words.append(word)
    counts = [0]*4
    for expected, start in starts:
        matches = candidates[start[0]] if start else []
        found = {page for i, page in matches if words[i:i+len(start)] == start}
        counts[distance(expected, found.pop() if len(found) == 1 else None)] += 1
    return counts


def private(root, exe, source):
    totals = dict(documents=0, anciens=0, sans_traces=0, erreurs=0, pages=[0]*4, débuts=[0]*4)
    failures = dict(refus=0, lecture=0, incidents=0)
    for path in source.iterdir():
        if path.suffix.casefold() != '.docx' or path.is_symlink() or not path.is_file():
            continue
        totals['documents'] += 1
        with tempfile.TemporaryDirectory(dir=root) as temp:
            folder = Path(temp)
            try:
                stage = 'lecture'
                source_dir = folder/'entree'
                source_dir.mkdir()
                ref = traces(private_copy(path, source_dir))
                if isinstance(ref, str):
                    totals[ref] += 1
                    continue
                count, starts = ref
                stage = 'incidents'
                pdf = convert(exe, path, folder)
                stage = 'lecture'
                pages = extract(pdf)
                stage = 'incidents'
                hits = locate(pages, starts)
                totals['pages'][distance(count, len(pages))] += 1
                totals['débuts'] = [a+b for a, b in zip(totals['débuts'], hits)]
            except Refusal:
                failures['refus'] += 1
            except ReadError:
                failures['lecture'] += 1
            except Exception:
                failures[stage] += 1
    totals['erreurs'] = sum(failures.values())
    report = dict(totals, mesurés=sum(totals['pages']), **failures)
    print(json.dumps(report, ensure_ascii=False))
    return totals


def compare(reference, actual):
    def flatten(pages):
        return [(word, i, x, y) for i, page in enumerate(pages, 1) for word, x, y in page]

    a, b = flatten(reference), flatten(actual)
    left, right = [w[0] for w in a], [w[0] for w in b]
    counts = Counter(left) & Counter(right)
    # Conserver les suites communes avant de rapprocher les mots déplacés.
    pairs = {}
    for i, j, size in SequenceMatcher(None, left, right, autojunk=False).get_matching_blocks():
        pairs.update((i+k, j+k) for k in range(size))
    used = set(pairs.values())
    rest = defaultdict(deque)
    for j, word in enumerate(right):
        if j not in used:
            rest[word].append(j)
    order = sum(counts.values()) - len(pairs)
    for i, word in enumerate(left):
        if i not in pairs and rest[word]:
            pairs[i] = rest[word].popleft()
    pages, distances, same = [], [], []
    for i, (_, page, x, y) in enumerate(a):
        other = b[pairs[i]] if i in pairs else None
        pages.append([page, other[1] if other else None])
        if other:
            distances.append(math.hypot(x-other[2], y-other[3]))
            if page == other[1]:
                same.append(distances[-1])

    def stats(values):
        if not values:
            return None
        values.sort()
        return [round(d, 2) for d in (statistics.median(values),
                                     values[math.ceil(.95*len(values))-1], values[-1])]

    return {'absents': list((Counter(left)-Counter(right)).elements()),
            'ajoutés': list((Counter(right)-Counter(left)).elements()),
            'hors_ordre': order, 'pages': pages, 'même_page': len(same),
            'appariés': len(pairs), 'positions_mm': stats(same),
            'toutes_positions_mm': stats(distances)}


def measure(reader, root, output, name, reference_pdf, actual_pdf):
    from lecture import sheet
    left, right = [reader.read(root/'formats.exe', pdf) for pdf in (reference_pdf, actual_pdf)]
    a, b = [[info for info, _ in pages] for pages in (left, right)]
    result = compare([info['mots'] for info in a], [info['mots'] for info in b])
    result.update(LibreOffice=a, Alchidocs=b)
    for i in range(max(len(a), len(b))):
        sheet(output/f'{name}-{i+1:02}.png', left[i][1] if i < len(a) else None,
              right[i][1] if i < len(b) else None)
    (output/(name+'.json')).write_text(json.dumps(result, ensure_ascii=False), 'utf8')
    print(name, len(a), len(b), len(result['absents']), len(result['ajoutés']), result['hors_ordre'],
          result['même_page'], result['appariés'], result['positions_mm'], flush=True)


def public(root, exe, output):
    from lecture import Reader
    output.mkdir()
    print('Document, pages de référence, pages obtenues, absents, ajouts, hors ordre, '
          'même page, appariés, écarts sur la même page en mm.')
    reader = Reader(OFFICE)
    failures = 0
    try:
        for path in generate(root, complete):
            try:
                with tempfile.TemporaryDirectory(dir=root) as work:
                    a, b = Path(work)/'reference', Path(work)/'bureau'
                    a.mkdir()
                    b.mkdir()
                    pdf = convert(exe, path, b, anonymous=False)
                    ref = reference(Path(work), path, a)
                    measure(reader, root, output, path.stem, ref, pdf)
            except Exception as error:
                print(path.stem, 'Mesure impossible.', type(error).__name__, flush=True)
                failures += 1
    finally:
        reader.destroy()
    return int(bool(failures))


def main(args):
    confidential = '--traces' in args
    if len(args) != 2 or args[0] not in ('--traces', '--sortie') or args[1].startswith('--'):
        if confidential:
            print('{"erreurs": 1}')
        else:
            print('Indiquez --sortie et un nouveau dossier ou --traces et le dossier à mesurer.')
        return 2
    try:
        folder = Path(args[1]).resolve()
        if Path.cwd() != HERE.parents[1]:
            raise ValueError
        if confidential:
            if not folder.is_dir() or not shutil.which('pdftotext'):
                raise ValueError
        elif folder.exists() or folder.is_relative_to(Path.cwd()) or not folder.parent.is_dir():
            raise ValueError
        with workspace() as temp:
            root = Path(temp)
            configure(root)
            exe = build(root, confidential)
            if confidential:
                return int(bool(private(root, exe, folder)['erreurs']))
            return public(root, exe, folder)
    except (Exception, KeyboardInterrupt) as error:
        if confidential:
            print('{"erreurs": 1}')
        else:
            print('Banc interrompu.', type(error).__name__)
        return 2


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
