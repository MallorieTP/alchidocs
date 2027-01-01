"""Petits documents Word fictifs. Aucun modèle ni fichier d’image à fournir."""
from struct import pack
from xml.sax.saxutils import escape
from zipfile import ZipFile, ZIP_DEFLATED
import zlib

W = 'http://schemas.openxmlformats.org/wordprocessingml/2006/main'
R = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
NS = f'xmlns:w="{W}" xmlns:r="{R}"'


STYLES = f"""<w:styles {NS}>
  <w:docDefaults>
    <w:rPrDefault><w:rPr>
      <w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Calibri" w:cs="Calibri"/>
      <w:sz w:val="22"/><w:szCs w:val="22"/><w:lang w:val="fr-FR"/>
    </w:rPr></w:rPrDefault>
    <w:pPrDefault><w:pPr><w:spacing w:after="160" w:line="259" w:lineRule="auto"/></w:pPr></w:pPrDefault>
  </w:docDefaults>
  <w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>
  <w:style w:type="paragraph" w:styleId="Heading1">
    <w:name w:val="heading 1"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/>
    <w:pPr><w:keepNext/><w:keepLines/><w:spacing w:before="240" w:after="0"/><w:outlineLvl w:val="0"/></w:pPr>
    <w:rPr><w:b/><w:sz w:val="32"/></w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Heading2">
    <w:name w:val="heading 2"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/>
    <w:pPr><w:keepNext/><w:keepLines/><w:spacing w:before="40" w:after="0"/><w:outlineLvl w:val="1"/></w:pPr>
    <w:rPr><w:b/><w:sz w:val="26"/></w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="ListParagraph">
    <w:name w:val="List Paragraph"/><w:basedOn w:val="Normal"/>
    <w:pPr><w:ind w:left="720"/><w:contextualSpacing/></w:pPr>
  </w:style>
  <w:style w:type="table" w:styleId="TableGrid">
    <w:name w:val="Table Grid"/>
    <w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr>
    <w:tblPr><w:tblBorders>
      {''.join(f'<w:{side} w:val="single" w:sz="8" w:color="202020"/>'
               for side in ('top', 'left', 'bottom', 'right', 'insideH', 'insideV'))}
    </w:tblBorders><w:tblCellMar>
      <w:top w:w="0" w:type="dxa"/><w:left w:w="108" w:type="dxa"/>
      <w:bottom w:w="0" w:type="dxa"/><w:right w:w="108" w:type="dxa"/>
    </w:tblCellMar></w:tblPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Header">
    <w:name w:val="header"/><w:basedOn w:val="Normal"/>
    <w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Footer">
    <w:name w:val="footer"/><w:basedOn w:val="Normal"/>
    <w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="FootnoteText">
    <w:name w:val="footnote text"/><w:basedOn w:val="Normal"/>
    <w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr>
    <w:rPr><w:sz w:val="20"/></w:rPr>
  </w:style>
  <w:style w:type="character" w:styleId="FootnoteReference">
    <w:name w:val="footnote reference"/><w:rPr><w:vertAlign w:val="superscript"/></w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Caption">
    <w:name w:val="caption"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/>
    <w:pPr><w:spacing w:after="200" w:line="240" w:lineRule="auto"/></w:pPr>
    <w:rPr><w:i/><w:sz w:val="18"/></w:rPr>
  </w:style>
</w:styles>"""
SETTINGS = f"""<w:settings {NS}><w:compat>
  <w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="15"/>
</w:compat></w:settings>"""


def png(width, height, rgb):
    def chunk(tag, data):
        return pack('>I', len(data)) + tag + data + pack('>I', zlib.crc32(tag+data))

    stride = 3*width
    rows = b''.join(b'\0'+rgb[i:i+stride] for i in range(0, len(rgb), stride))
    return (b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', pack('>IIBBBBB', width, height, 8, 2, 0, 0, 0))
            + chunk(b'IDAT', zlib.compress(rows)) + chunk(b'IEND', b''))


def write(path, body, parts, section):
    def rel(key, kind, target):
        return f'<Relationship Id="{key}" Type="{R}/{kind}" Target="{target}"/>'

    def relationships(content):
        return ('<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
                + content + '</Relationships>')

    types = ('<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">'
             '<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>'
             '<Default Extension="png" ContentType="image/png"/>')
    links = ''
    document = f'<w:document {NS}><w:body>{body}{section}</w:body></w:document>'
    with ZipFile(path, 'w', ZIP_DEFLATED) as z:
        package = rel('doc', 'officeDocument', 'word/document.xml')
        if 'app' in parts:
            package += rel('app', 'extended-properties', 'docProps/app.xml')
            types += ('<Override PartName="/docProps/app.xml" ContentType="application/vnd.'
                      'openxmlformats-officedocument.extended-properties+xml"/>')
            z.writestr('docProps/app.xml', parts['app'])
        z.writestr('_rels/.rels', relationships(package))
        for key, data in dict(document=document, **parts).items():
            if key == 'app':
                continue
            file = 'media/image.png' if key == 'image' else key+'.xml'
            if key != 'document':
                links += rel(key, key, file)
            if key != 'image':
                kind = 'document.main' if key == 'document' else key
                types += (f'<Override PartName="/word/{file}" ContentType="application/vnd.'
                          f'openxmlformats-officedocument.wordprocessingml.{kind}+xml"/>')
            z.writestr('word/'+file, data)
        z.writestr('word/_rels/document.xml.rels', relationships(links))
        z.writestr('[Content_Types].xml', types+'</Types>')


def p(text, props='', font='', extra='', style='Normal'):
    if style:
        props = f'<w:pStyle w:val="{style}"/>'+props
    runs = '</w:t><w:tab/><w:t>'.join(map(escape, text.split('\t')))
    return (f'<w:p><w:pPr>{props}</w:pPr><w:r><w:rPr>{font}</w:rPr>'
            f'<w:t>{runs}</w:t>{extra}</w:r></w:p>')


def section(links='', landscape=False):
    size = 'w:w="16838" w:h="11906" w:orient="landscape"' if landscape else 'w:w="11906" w:h="16838"'
    return (f'<w:sectPr>{links}<w:pgSz {size}/><w:pgMar w:top="1440" w:bottom="1440" '
            'w:left="1440" w:right="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr>')


def table(n, merge=False, long_word=False):
    widths = (3000, 1800, 4200) if long_word else (3000, 3000, 3000)
    grid = ''.join(f'<w:gridCol w:w="{width}"/>' for width in widths)
    articles = ('Compresses', 'Gants', 'Masques') if long_word else ('Pinceaux', 'Crayons', 'Cahiers')
    rows = ''
    for i in range(n+1):
        header = '<w:tblHeader/>' if not i else ''
        values = ['Lot', 'Article', 'Quantité'] if not i else [
            f'Lot {i:03}', articles[i % 3], str(10+i)]
        if long_word and i == 2:
            values[1] = 'Électroencéphalographe'
        if merge and not i:
            values = ['Matériel scolaire', 'Quantité']
        cells = ''
        for j, text in enumerate(values):
            span = len(values) == 2 and not j
            prop = '<w:gridSpan w:val="2"/>' if span else ''
            cells += (f'<w:tc><w:tcPr><w:tcW w:w="{6000 if span else widths[j]}" w:type="dxa"/>'
                      f'{prop}</w:tcPr>{p(text)}</w:tc>')
        rows += f'<w:tr><w:trPr><w:trHeight w:val="500"/>{header}</w:trPr>{cells}</w:tr>'
    return ('<w:tbl><w:tblPr><w:tblStyle w:val="TableGrid"/><w:tblW w:w="9000" w:type="dxa"/>'
            '<w:tblLayout w:type="fixed"/></w:tblPr>'
            f'<w:tblGrid>{grid}</w:tblGrid>{rows}</w:tbl><w:p/>')


def numbering():
    nums = refs = ''
    for i, fmt, label in [(1, 'bullet', '•'), (2, 'decimal', '%1.')]:
        nums += (f'<w:abstractNum w:abstractNumId="{i}"><w:lvl w:ilvl="0"><w:start w:val="1"/>'
                 f'<w:numFmt w:val="{fmt}"/><w:lvlText w:val="{label}"/>'
                 '<w:pPr><w:ind w:left="720" w:hanging="360"/></w:pPr></w:lvl></w:abstractNum>')
        refs += f'<w:num w:numId="{i}"><w:abstractNumId w:val="{i}"/></w:num>'
    return f'<w:numbering {NS}>{nums}{refs}</w:numbering>'


def item(text, number=1):
    return p(text, f'<w:numPr><w:ilvl w:val="0"/><w:numId w:val="{number}"/></w:numPr>',
             style='ListParagraph')


def header(text):
    return f'<w:hdr {NS}>'+p(text, style='Header')+'</w:hdr>'


def cases():
    text = ('Les planches de chêne sèchent dans un atelier aéré. Le menuisier vérifie leur épaisseur '
            'avant de préparer les étagères. Une seconde mesure permet d’ajuster chaque découpe. ')
    yield 'titres', ''.join(p(f'Étape {i}', style='Heading1')+p((text*4).strip()) for i in range(1, 9)), {}
    yield 'justification', p((text*3).strip(), '<w:jc w:val="both"/>'), {}

    body = ''.join(item(line, i) for i in (1, 2)
                   for line in ('Ouvrir la salle.', 'Préparer les chaises.', 'Accueillir les adhérents.'))
    yield 'listes', body, {'numbering': numbering()}
    yield 'tableau', table(4), {}
    yield 'inventaire', table(84), {}
    yield 'fusion', table(4, True), {}
    br = '<w:br w:type="page"/>'
    yield 'pagination', p('Accueil du cabinet.', extra=br)+p('Horaires de consultation.'), {
        'header': header('Centre de santé'),
        'footer': (f'<w:ftr {NS}><w:p><w:pPr><w:pStyle w:val="Footer"/></w:pPr><w:r><w:t xml:space="preserve">Page </w:t></w:r>'
                   '<w:fldSimple w:instr="PAGE"><w:r><w:t>1</w:t></w:r></w:fldSimple></w:p></w:ftr>')}
    yield 'sauts', p('Lecture.', extra=br)+p('Calcul.', extra=br)+p('Musique.'), {}
    yield 'paysage', p('Bureau d’études.', section())+p('Plan du jardin.'), {}
    yield 'montants', ''.join(p(line, '<w:tabs><w:tab w:val="right" w:pos="8000"/></w:tabs>')
                              for line in ('Tissu\t1 248,50 €', 'Fil\t7,30 €', 'Total\t1 255,80 €')), {}
    drawing = """<w:drawing xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
        xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
        xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture">
        <wp:inline><wp:extent cx="2160000" cy="1080000"/><wp:docPr id="1" name="Nuancier"/>
        <a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">
        <pic:pic><pic:nvPicPr><pic:cNvPr id="2" name="Nuancier"/><pic:cNvPicPr/></pic:nvPicPr>
        <pic:blipFill><a:blip r:embed="image"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>
        <pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="2160000" cy="1080000"/></a:xfrm>
        <a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic>
        </a:graphicData></a:graphic></wp:inline></w:drawing>"""
    colors = b''.join(bytes.fromhex(c)*40 for c in ('165675', '57af96', 'efb847'))
    yield 'image', p('', extra=drawing)+p('Figure 1. Nuancier de la boutique.', style='Caption'), {'image': png(120, 60, colors*60)}
    mark = '<w:r><w:rPr><w:rStyle w:val="FootnoteReference"/></w:rPr>'
    note = ('<w:footnote w:id="1"><w:p><w:pPr><w:pStyle w:val="FootnoteText"/></w:pPr>'
            f'{mark}<w:footnoteRef/></w:r><w:r><w:t xml:space="preserve"> Mesure sous abri.</w:t>'
            '</w:r></w:p></w:footnote>')
    body = ('<w:p><w:r><w:t>Température du jardin</w:t></w:r>'
            f'{mark}<w:footnoteReference w:id="1"/></w:r></w:p>')
    yield 'note', body, {'footnotes': f'<w:footnotes {NS}>{note}</w:footnotes>'}
    yield 'polices', ''.join(p(f'{font} — Les élèves lisent à voix haute.',
                               font=f'<w:rFonts w:ascii="{font}" w:hAnsi="{font}"/>')
                             for font in ('Arial', 'Calibri', 'Times New Roman', 'Segoe UI')), {}
    yield 'accents', p('À l’école, les élèves écrivent « cœur », « Noël » et « façade ». Coût : 12,50 €.'), {}


def complete():
    yield from cases()

    # Le même début de ligne permet de mesurer séparément l’interligne et l’espace après.
    lines = ('Le bureau étudie les besoins de la commune.', 'Le devis comprend les relevés sur place.',
             'Le projet sera présenté au conseil.')
    continuation = '<w:br/><w:t>Le plan indique les accès.</w:t>'
    for name in ('sans-styles', 'times'):
        props = font = ''
        if name == 'times':
            props = '<w:spacing w:line="360" w:lineRule="auto"/>'
            font = '<w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman"/><w:sz w:val="24"/>'
        yield name, ''.join(p(line, props, font, extra=continuation, style=None) for line in lines), {}
    yield 'mot-long', table(36, long_word=True), {}
    # Les lignes du registre laissent juste la place du titre, sans saut de page imposé.
    register = ''.join(p(f'Parcelle {i}. Le sol est humide.',
                         '<w:spacing w:after="0" w:line="400" w:lineRule="exact"/>') for i in range(1, 34))
    yield 'titre-lie', register+p('Travaux à prévoir', style='Heading1')+p(
        'Les jardiniers attendront que la terre sèche avant de planter les bulbes.'), {}
    letter = (p('À l’équipe pédagogique de l’école', '<w:jc w:val="right"/>')
              +p('Le 12 mars 2027', '<w:jc w:val="right"/>')
              +p('Objet de la lettre', style='Heading2')+p('Invitation à un atelier de jardinage')
              +p('Madame, Monsieur,')
              +p('Notre association invite votre classe au jardin partagé le 6 avril à neuf heures. '
                 'Les enfants apprendront à semer des graines et à reconnaître les jeunes pousses.')
              +p('Merci de prévoir le matériel suivant pour chaque élève.')
              +item('Une paire de gants.')+item('Un petit pot.')+item('Un crayon.')
              +p('Pouvez-vous nous confirmer le nombre de participants avant le 25 mars ? '
                 'En cas de pluie, nous installerons les tables dans la serre.')
              +p('Nous vous remercions de votre réponse et vous adressons nos salutations cordiales.')
              +p("La responsable de l'association", '<w:jc w:val="right"/>'))
    yield 'lettre', letter, {'header': header('Association du jardin partagé'), 'numbering': numbering()}


def generate(root, corpus=cases):
    for name, body, parts in corpus():
        links = ''.join(f'<w:{kind}Reference w:type="default" r:id="{kind}"/>'
                        for kind in ('header', 'footer') if kind in parts)
        parts['settings'] = SETTINGS
        parts['app'] = ('<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/'
                        'extended-properties"><Application>Banc de rendu</Application></Properties>')
        if name != 'sans-styles':
            parts['styles'] = STYLES
        path = root/(name+'.docx')
        write(path, body, parts, section(links, name == 'paysage'))
        yield path
