# gardien

[![ci](https://github.com/PiotrGc/gardien/actions/workflows/ci.yml/badge.svg)](https://github.com/PiotrGc/gardien/actions/workflows/ci.yml)

**Il dit quand un fichier sensible de mon PC change** : clés SSH, services systemd, configuration du shell, PAM. C'est par là qu'un intrus s'installe pour revenir.

Écrit en Go, avec la bibliothèque standard seulement, sur le principe de Tripwire et d'AIDE. Il tourne sur mon PC, sans root, et envoie ce qu'il voit à [sonde](https://github.com/PiotrGc/sonde), mon mini-SIEM. Projet d'apprentissage, je suis étudiant en L2 informatique.

## Comment ça marche
```mermaid
flowchart LR
    fichiers["Fichiers sensibles"] -- "inotify réveille" --> gardien
    horloge["Toutes les 5 minutes"] --> gardien
    reference[("Photo de référence<br/>SHA-256, droits, propriétaire")] -- "comparée au disque" --> gardien
    gardien -- "une ligne par changement<br/>et un signe de vie" --> journal["Journal JSON"]
    journal --> sonde -- "alerte" --> telephone["Téléphone"]
```
1. Sur un PC sain, il prend une **photo** de chaque fichier surveillé.
2. Le noyau le **réveille** quand quelque chose bouge. inotify peut perdre des événements : il ne fait que réveiller, et c'est toujours une nouvelle photo qui décide.
3. Il écrit ce qui a changé, **jamais le contenu** du fichier.

## Une alerte
Quelqu'un ajoute sa clé SSH pour pouvoir revenir (chemin fictif) :
```
modifie   /home/exemple/.ssh/authorized_keys (contenu, taille)
```
```json
{"ts":"2026-12-26T17:00:00.123Z","action":"modifie","chemin":"/home/exemple/.ssh/authorized_keys","type":"fichier","champs":["contenu","taille"],"droits":"0600"}
```
sonde la range sous la technique [T1098.004](https://attack.mitre.org/techniques/T1098/004/) de MITRE ATT&CK (clés SSH autorisées).

## Ce qui le protège
- **Isolé par systemd** : disque en lecture seule sauf son journal, aucun réseau, appels système filtrés, 256 Mo au plus.
- **Pas de course entre vérifier et lire** : il descend de dossier ouvert en dossier ouvert et vérifie qu'il lit bien le fichier qu'il a vu. Un test échange fichiers et liens pendant qu'il lit.
- **Son silence se voit** : un signe de vie toutes les 5 minutes. Arrêté ou gelé, il se tait.
- **Une référence refaite se voit** : son empreinte est écrite au journal du système à chaque démarrage, et je la garde aussi hors du PC.
- **Rien n'est ignoré en silence** : illisible, trop gros ou changeant sans arrêt, c'est signalé.

## Ses limites
- **Un intrus qui a mon compte peut l'arrêter ou le remplacer.** Il laisse des traces ; s'il devient root, il peut les effacer.
- **Il prévient, il n'empêche rien.**
- Un changement annulé en moins d'une seconde peut lui échapper.
- Une mise à jour du système déclenche des alertes : à moi de les reconnaître, puis de refaire la référence.
- Au démarrage du PC, ce qu'il écrit avant que sonde écoute reste dans son journal et n'arrive pas au téléphone.

La liste complète est dans [docs/DETAILS.md](docs/DETAILS.md#limites).

## En service
<!-- À REMPLIR LE 3 JANVIER : python3 scripts/chiffres.py --trier, coller les nombres, puis enlever ce commentaire.
     Les signes de vie n'existent que depuis la 0.7.0 (30/12/2026) : ne pas présenter les heures comme une semaine. -->
| Du 27/12/2026 au 3/01/2027 | |
|---|---|
| Jours où gardien a écrit | **À REMPLIR** |
| Contrôles complets, depuis le 30/12/2026 | **À REMPLIR** |
| Alertes | **À REMPLIR** |
| — dont voulues (moi, ou une mise à jour) | **À REMPLIR** |
| — dont mes essais (fichiers témoins) | **À REMPLIR** |
| — dont fausses (rien n'avait changé) | **À REMPLIR** |
| — dont inexpliquées | **À REMPLIR** |

Calculés par [scripts/chiffres.py](scripts/chiffres.py) depuis le journal. C'est moi qui juge chaque alerte.

## L'essayer
Il faut Linux et Docker : Go tourne dans une image épinglée, rien à installer.
```sh
bash scripts/go.sh go build -trimpath -ldflags="-s -w" -o gardien .
./gardien -liste chemins.txt -photo reference.json   # une fois (modèle à adapter : exemples/chemins.txt)
./gardien -comparer reference.json                   # ce qui a changé depuis
```
Pour l'installer comme service, sans `sudo` : `bash scripts/installer.sh chemins.txt`.

## Comment c'est testé
- Tests Go avec `-race`, Semgrep et Gitleaks à chaque envoi.
- **75 mutations** : un script casse le code exprès, et vérifie qu'un test le voit à chaque fois.
- Le service est installé pour de vrai, à part, puis malmené : tué, gelé, arrêté sans trace.
