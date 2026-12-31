#!/usr/bin/env python3
"""Les chiffres du README, calculés depuis le journal de gardien.

Lancer :  python3 scripts/chiffres.py             les nombres, sans juger les alertes
          python3 scripts/chiffres.py --trier     demande d'abord, alerte par alerte, d'où elle venait
          python3 scripts/chiffres.py --essai     vérifie ce programme sur un faux journal

La sortie ne contient QUE des nombres : elle peut être collée dans le README, qui est public. Avec --trier, les chemins
sont montrés à l'écran (sortie d'erreur) pour que je puisse juger, et rien n'est gardé.
"""
import json
import sys
from datetime import datetime, timedelta
from pathlib import Path

JOURNAL = Path.home() / ".local/state/gardien/gardien.log"
# Deux signes de vie séparés de plus : le PC était éteint, en veille, ou gardien arrêté. La période est de 5 minutes.
TROU = timedelta(minutes=6)
# Les lignes d'un même contrôle s'écrivent en quelques millisecondes : c'est une seule alerte pour celui qui la reçoit.
MEME_ALERTE = timedelta(seconds=2)
# Le programme ne peut pas savoir si un changement était voulu : c'est à moi de le dire.
REPONSES = {"v": "voulues (moi, ou une mise à jour)", "e": "essais (fichiers témoins)",
            "f": "fausses (rien n'avait changé)", "i": "inexpliquées"}


def lire(fichiers):
    """Rend les lignes du journal, de la plus vieille à la plus récente, et le nombre de lignes abîmées."""
    lignes, abimees = [], 0
    for fichier in fichiers:
        for brute in fichier.read_bytes().splitlines():
            try:
                ligne = json.loads(brute)
                ligne["quand"] = datetime.fromisoformat(ligne["ts"])
                ligne["action"]
            except (ValueError, KeyError, TypeError):
                abimees += 1
                continue
            lignes.append(ligne)
    return lignes, abimees


def compter(lignes):
    """Rend les nombres, et les alertes : des listes de changements signalés ensemble."""
    signes = [l["quand"] for l in lignes if l["action"] == "en_vie"]
    changements = [l for l in lignes if l["action"] != "en_vie"]
    alertes = []
    for c in changements:
        if alertes and c["quand"] - alertes[-1][-1]["quand"] <= MEME_ALERTE:
            alertes[-1].append(c)
        else:
            alertes.append([c])
    surveille = sum((b - a for a, b in zip(signes, signes[1:]) if timedelta(0) < b - a <= TROU), timedelta(0))
    return {
        "Jours où gardien a écrit": len({l["quand"].astimezone().date() for l in lignes}),
        "Contrôles complets (signes de vie)": len(signes),
        "Heures surveillées, d'après ces signes": round(surveille.total_seconds() / 3600, 1),
        "Alertes": len(alertes),
        "Changements signalés": len(changements),
        # Relancé, gardien redit tout ce qui diffère encore de la référence : le même changement revient.
        "Changements différents": len({(c["action"], c.get("chemin")) for c in changements}),
    }, alertes


def trier(alertes, demander):
    """Fait juger chaque alerte et rend le nombre de chaque réponse."""
    total = dict.fromkeys(REPONSES.values(), 0)
    for n, alerte in enumerate(alertes, 1):
        montre = [f"  {c['action']:<9} {c.get('chemin')!r}" for c in alerte]  # !r : un chemin piégé ne pilote pas l'écran
        texte = f"\nAlerte {n}/{len(alertes)}, {alerte[0]['quand'].astimezone():%d/%m %H:%M}\n" + "\n".join(montre)
        while (reponse := demander(texte)) not in REPONSES:
            pass
        total[REPONSES[reponse]] += 1
    return {f"— dont {nom}": combien for nom, combien in total.items()}


def demander_ecran(texte):
    print(texte, "\n(v)oulue, (e)ssai, (f)ausse, (i)nexpliquée ? ", end="", file=sys.stderr, flush=True)
    reponse = sys.stdin.readline()
    if not reponse:
        sys.exit("\nTri interrompu : aucun chiffre donné.")
    return reponse.strip().lower()


def essai():
    """Un faux journal dont les réponses sont connues, et la preuve qu'aucun chemin ne sort."""
    import tempfile
    with tempfile.TemporaryDirectory() as d:
        journal = Path(d, "j")
        journal.write_text("\n".join([
            '{"ts":"2026-12-26T10:00:00.000Z","action":"en_vie"}',
            '{"ts":"2026-12-26T10:05:00.000Z","action":"en_vie"}',
            '{"ts":"2026-12-26T10:06:00.000Z","action":"modifie","chemin":"/home/exemple/SECRET"}',
            '{"ts":"2026-12-26T10:06:00.004Z","action":"ajoute","chemin":"/home/exemple/SECRET2"}',
            'ligne coupée', '["pas un objet"]', '{"ts":"2026-12-26T10:07:00.000Z"}',
            '{"ts":"2026-12-28T12:00:00.000Z","action":"modifie","chemin":"/home/exemple/SECRET"}',
            '{"ts":"2026-12-28T12:00:05.000Z","action":"en_vie"}',  # deux jours après : un trou, pas 50 heures surveillées
            '{"ts":"2026-12-28T12:05:05.000Z","action":"en_vie"}']), encoding="utf-8")
        lignes, abimees = lire([journal])
        nombres, alertes = compter(lignes)
        assert abimees == 3, abimees
        assert list(nombres.values()) == [2, 4, 0.2, 2, 3, 2], nombres
        reponses, vus = iter(["x", "v", "i"]), []  # « x » n'est pas une réponse : la question est reposée
        tri = trier(alertes, lambda texte: vus.append(texte) or next(reponses))
        assert list(tri.values()) == [1, 0, 0, 1] and len(vus) == 3, tri
        assert "SECRET" in vus[0] and "SECRET" not in tableau(nombres | tri, abimees)
    print("ok")


def tableau(nombres, abimees):
    """Les nombres en Markdown, prêts à coller dans le README."""
    lignes = ["| Mesure | Nombre |", "|---|---|"] + [f"| {nom} | {str(n).replace('.', ',')} |" for nom, n in nombres.items()]
    return "\n".join(lignes + ([f"\nLignes abîmées, pas comptées : {abimees}"] if abimees else []))


def main():
    if sys.argv[1:] == ["--essai"]:
        return essai()
    if sys.argv[1:] not in ([], ["--trier"]):
        sys.exit(__doc__)
    fichiers = [f for f in (JOURNAL.with_name(JOURNAL.name + ".1"), JOURNAL) if f.exists()]
    if not fichiers:
        sys.exit("Aucun journal : gardien n'est pas en service ici.")
    lignes, abimees = lire(fichiers)
    nombres, alertes = compter(lignes)
    if sys.argv[1:]:
        nombres |= trier(alertes, demander_ecran)
    print(tableau(nombres, abimees))


if __name__ == "__main__":
    main()
