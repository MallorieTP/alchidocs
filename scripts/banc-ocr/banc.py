"""Depuis la racine du dépôt, lancer python -B scripts/banc-ocr/banc.py."""
import argparse
import json
import math
import os
from pathlib import Path
import re
import shutil
import statistics
import subprocess as sp
import tempfile
import zlib

from modes import check_modes
from pages import sample, norm, distance, exact

HERE = Path(__file__).resolve().parent


def lines(pdf):
    # Lecture limitée aux flux de texte produits ici, sans ouvrir de PDF reçu.
    data = pdf.read_bytes()
    words = []
    for m in re.finditer(rb'\bstream\r?\n(?=x)', data):
        stream = zlib.decompress(data[m.end():])
        if not stream.startswith(b'q BT /OCR 1 Tf 3 Tr'):
            continue
        for line in stream.splitlines()[1:-1]:
            matrix, value = line.split(b' Tm <')
            a, b, c, d, x, y = map(float, matrix.split())
            scale = math.hypot(a, b)
            # Projection dans le repère des lignes, même à 90 degrés.
            u, v = (a*x + b*y)/scale, (b*x - a*y)/scale
            height = .85*math.hypot(c, d)
            word = bytes.fromhex(value[:-4].decode()).decode('cp1252')
            words.append((v - .35*height, u, height, word))
    if not words:
        return ''
    gap = .8 * statistics.median(w[2] for w in words)
    rows = []
    for word in sorted(words):
        if not rows or word[0] - rows[-1][0][0] > gap:
            rows.append([])
        rows[-1].append(word)
    return norm(' '.join(w[3] for row in rows for w in sorted(row, key=lambda w: w[1])))


def extract(pdf):
    return norm(sp.check_output(['pdftotext', '-layout', '-enc', 'UTF-8', pdf, '-']).decode('utf8'))


def image(pdf):
    data = pdf.read_bytes()
    streams = []
    for match in re.finditer(rb'<<([^<>]*?/Subtype\s*/Image[^<>]*?)>>\s*stream\r?\n', data):
        size = int(re.search(rb'/Length\s*(\d+)', match[1])[1])
        streams.append(data[match.end():match.end()+size])
    assert len(streams) == 1 and streams[0]
    return streams[0]


KINDS = ('scan300', 'scan150', 'rotation', 'nette', 'pente', 'contraste',
         'leger', 'flou', 'petite', 'quart')


def run(root, phases):
    os.environ.update(TEMP=str(root), TMP=str(root), GOTMPDIR=str(root),
                      CGO_ENABLED='0', GOTOOLCHAIN='local', GOPROXY='off', GOSUMDB='off')
    refs = [sample(n) for n in range(10)]
    (root/'ref.json').write_text(json.dumps(refs), 'ascii')
    images = root/'images'
    images.mkdir()
    # PowerShell ne sert qu'à fabriquer les images avec les polices du poste.
    sp.run(['powershell.exe', '-NoProfile', '-NonInteractive', '-Command', r"""
$ErrorActionPreference='Stop'
Add-Type -TypeDefinition (Get-Content -Raw -Encoding utf8 scripts/banc-ocr/Pages.cs) -ReferencedAssemblies System.Drawing
foreach($p in (Get-Content -Raw "$env:TEMP/ref.json" | ConvertFrom-Json)){
    [Pages]::Generate("$env:TEMP/images",$p.n,$p.text)
}
"""], check=True)
    for phase in phases:
        exe = root/'alchidocs.exe'
        link = '-H=windowsgui -X alchidocs/internal/cli.Version=0.4.0'
        if phase == 'avant':
            link += ' -X alchidocs/internal/ocr.baseline=avant'
        flags = ['-ldflags', link]
        sp.run(['go', 'build', '-p', '1', '-tags', 'noasm purego', *flags, '-o', exe, './cmd/alchidocs'], check=True)
        out = root/phase
        result = json.loads(sp.check_output([exe, '--in', images, '--out', out, '--ocr', '--json'], timeout=1300))
        assert len(result['made']) == len(KINDS)*len(refs) and not result['skipped']
        for item in result['made']:
            assert not item['ocr']['failed'] and not item['ocr']['skipped'], item['ocr']
        for kind in KINDS:
            edits = chars = found = 0
            for n, ref in enumerate(refs):
                pdf = out/f'p{n+1:02}-{kind}.pdf'
                text = lines(pdf)
                original = norm(ref['text'])
                edits += distance(original, text)
                chars += len(original)
                extracted = extract(pdf)
                found += all(exact(extracted, ref[k]) for k in ('dossier', 'facture', 'montant'))
            print(phase, kind, f'{edits}/{chars} = {100*edits/chars:.2f} %', f'{found}/10', flush=True)
    name = 'p01-scan150'
    plain = json.loads(sp.check_output([exe, '--in', images, '--out', root/'sans', '--json'], timeout=600))
    assert len(plain['made']) == len(refs)*len(KINDS) and not plain['skipped']
    for item in plain['made']:
        pdf = Path(item['pdf'])
        assert image(out/pdf.name) == image(pdf), pdf.name
    print('Les 100 flux image sont identiques avec et sans OCR.', flush=True)
    with_text = out/(name+'.pdf')
    without = root/'sans'/(name+'.pdf')
    assert image(with_text) == image(without) and not extract(without)
    text = extract(with_text)
    for field in ('Dossier 4512', 'Facture 2026-118', '1 248,50 €'):
        assert exact(text, field), text
    print('Dossier 4512, Facture 2026-118, 1 248,50 EUR. Flux image identique,', len(image(with_text)), 'octets.')
    check_modes(root, exe, images/(name+'.png'), extract)
    # Les images ont fini de servir séparément. Les réunir sans les dupliquer.
    group = root/'groupe'
    group.mkdir()
    (images/'p01-nette.jpg').rename(group/'lot.jpg')
    (images/'p02-scan300.png').rename(group/'lot (2).png')
    result = json.loads(sp.check_output([exe, '--in', group, '--out', root/'reuni',
                                        '--ocr', '--json'], timeout=100))
    assert len(result['made']) == 1 and not result['skipped']
    item = result['made'][0]
    assert item['pages'] == item['ocr']['read'] == 2
    text = extract(item['pdf'])
    assert all(exact(text, ref['dossier']) for ref in refs[:2])
    print('Document de deux pages. Les deux numéros de dossier sont présents.')


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--phase', choices=['avant', 'apres'])
    args = parser.parse_args()
    if not __debug__:
        parser.error("Les contrôles exigent Python sans option d’optimisation.")
    assert Path.cwd() == HERE.parents[1] and shutil.disk_usage('.').free > 2**30
    assert shutil.which('pdftotext') and distance('abc', 'ac') == 1
    with tempfile.TemporaryDirectory(dir=HERE) as directory:
        run(Path(directory), [args.phase] if args.phase else ['avant', 'apres'])
