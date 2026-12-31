import re, unicodedata
DATA=[
("Fiche d’intervention","Évreux","Nîmes","4512","2026-118","1 248,50","28/02/2026","Vérifier la pression du circuit avant la remise en service.",2),
("Compte rendu de chantier","Besançon","Créteil","0807","2026-009","80,05","03/03/2026","Reporter la réunion suivante au mardi matin.",-3),
("Devis de réparation","Orléans","Sète","7711","2026-314","712,00","14/04/2026","Pièces commandées, délai annoncé de huit jours.",4),
("Entretien des espaces verts","Mâcon","Liège","6098","2026-455","3 090,90","30/05/2026","Prévoir un second passage à l’automne.",-5),
("Compte rendu d’assemblée","Chambéry","Lyon","1001","2026-512","18,70","18/06/2026","Le budget a été adopté à l’unanimité.",3),
("Bon de commande","Rouen","Alès","3326","2026-600","950,01","01/07/2026","Livrer avant neuf heures, entrée côté cour.",-2),
("Rapport de visite","Saint-Étienne","Reims","9450","2026-701","2 005,08","08/08/2026","Aucune anomalie relevée dans les locaux visités.",5),
("Programme de formation","Angoulême","Épinal","2063","2026-872","615,60","21/09/2026","Apporter un ordinateur portable et un bloc-notes.",-4),
("Relevé de mesures","Clichy","Aix-en-Provence","5078","2026-980","49,99","31/10/2026","Refaire la série si l’écart dépasse deux millimètres.",2.5),
("Note de synthèse","Béziers","Quimper","8180","2026-999","10 101,10","24/12/2026","Joindre le plan relu et daté au dossier.",-3.5)]
def sample(n):
    title,a,b,ref,inv,total,date,note,angle=DATA[n]
    text=f"""{title}
Dossier {ref}
Facture {inv}
Date de la prestation : {date}
Lieu : {a}. Siège du client : {b}.
Rendez-vous à 08 h {10+n:02d}, salle {n+1}.
Le détail ci-dessous a été vu avec le client.
Désignation\tQuantité\tDurée prévue
Séances de travail\t{12+n}\t{360+n*30} min
Pièces remplacées\t{3+n}\t{75+n*25} min
Contrôles réalisés\t{20+n}\t{40+n*2} min
Montant TTC : {total} €
Règlement à trente jours par virement.
Observations
{note}
Document relu avant envoi au client.
Remarques éventuelles à préciser par écrit.
Bon pour accord, date et nom du client"""
    return dict(n=n,text=text,angle=angle,dossier='Dossier '+ref,facture='Facture '+inv,montant=total+' €')
def norm(s):
    return ' '.join(unicodedata.normalize('NFC',s).split())
def distance(a,b):
    # Distance de Levenshtein calculée en parallèle sur les bits.
    if not a:return len(b)
    masks={}
    for i,c in enumerate(a):masks[c]=masks.get(c,0)|(1<<i)
    plus,minus,score,high=-1,0,len(a),1<<(len(a)-1)
    for c in b:
        m=masks.get(c,0)
        v=m|minus
        h=(((m&plus)+plus)^plus)|m
        ph=minus|~(h|plus)
        mh=plus&h
        score+=bool(ph&high)-bool(mh&high)
        ph=(ph<<1)|1
        plus=(mh<<1)|~(v|ph)
        minus=ph&v
    return score
def exact(s,field):
    return int(re.search(r'(?<!\w)'+re.escape(field)+r'(?!\w)',s) is not None)
