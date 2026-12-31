# gardien en détail

Toutes les options, le service, le journal et la liste complète des limites. Pour comprendre le projet en deux minutes : le [README](../README.md).

## Utilisation
```sh
bash scripts/go.sh go build -trimpath -ldflags="-s -w" -o gardien .

./gardien -liste chemins.txt -photo reference.json   # une fois, sur un PC sain (modèle : exemples/chemins.txt)
./gardien -comparer reference.json                   # ce qui a changé depuis
./gardien -comparer reference.json -journal gardien.log   # et une ligne JSON par changement
./gardien -comparer reference.json -journal gardien.log -suivre   # sans s'arrêter (Ctrl+C)
./gardien -comparer reference.json -attendue 9f2c…   # refuse une référence refaite par quelqu'un d'autre
./gardien -comparer reference.json -avec autre.json  # deux références entre elles, sans lire le disque
```
```
ajoute    /home/exemple/.config/systemd/user/maj.service
modifie   /home/exemple/.ssh/authorized_keys (contenu, taille)
modifie   /home/exemple/bin/outil (droits : 0755 → 4755)
illisible /etc/ssh/cle (permission denied)
```
Code de sortie : 0 rien de neuf, 1 quelque chose à regarder, 2 une erreur. Après un changement voulu, on range l'ancienne référence et on en refait une : gardien refuse de l'écraser.

### En continu
Avec `-suivre`, inotify (le noyau) réveille gardien, qui reprend une photo une seconde plus tard et dit chaque nouveau changement une fois. inotify ne fait que réveiller : il peut perdre des événements, donc seule la photo compte. Un contrôle complet a aussi lieu toutes les 5 minutes (`-periode`). Un fichier resté illisible n'est redit que s'il est encore touché. Relancé, gardien redit tout ce qui diffère encore de la référence.

### Le signe de vie
Quand rien ne change, gardien n'a rien à dire. Arrêté ou gelé, non plus. Pour les distinguer, `-suivre` avec `-journal` écrit une ligne au démarrage, puis à la fin de chaque contrôle complet (`-periode`) :
```json
{"ts":"2026-12-26T17:05:00.123Z","action":"en_vie"}
```
Elle veut dire : « tout vient d'être relu, et ce qui a changé est écrit plus haut ». C'est son **absence** qui doit alerter, chez celui qui lit le journal. Avec la période de 5 minutes, il faut compter plus de 10 minutes de silence : au réveil d'une mise en veille, le signe suivant peut mettre 5 minutes à venir.

**Mettre sonde à jour avant gardien** : jusqu'à la version 1.4.0, sonde prend cette ligne pour une ligne abîmée, et alerte.

### En service
Un service systemd de mon compte, sans `sudo`. `installer.sh` installe ce qui est dans le dossier : il dit la version et la branche, et demande si ce n'est pas `main` sans modification.
```sh
bash scripts/installer.sh chemins.txt   # compile, installe, prend la référence, démarre
bash scripts/reference.sh               # après un changement voulu : montre, demande, puis refait la référence
bash scripts/reference.sh EMPREINTE     # vérifie que la référence est celle dont j'ai noté l'empreinte ailleurs
bash scripts/installer.sh               # met à jour, en gardant la liste et la référence
bash scripts/desinstaller.sh            # enlève le service et le programme
```
| Quoi | Où |
|---|---|
| Journal | `~/.local/state/gardien/gardien.log` |
| Liste et référence | `~/.config/gardien/` |
| Service | `~/.config/systemd/user/gardien.service` |

Le service ne peut écrire que dans son dossier de journal. Il n'a ni réseau, ni nouveau droit possible, et 256 Mo de mémoire au plus. `reference.sh` prend d'abord la nouvelle photo, montre ce qu'elle change (chemins retirés de la liste compris), et c'est exactement elle qui devient la référence si je réponds oui. Tué ou planté, il redémarre. Arrêté à la main, il apparaît dans `systemctl --user --failed`. Gelé, ou arrêté par un réglage qui fait taire systemd, seul son signe de vie manque. `scripts/test-service.sh` essaie tout ça pour de vrai, dans un dossier temporaire.

### Le journal
Une ligne JSON par changement, que sonde lit, en plus du signe de vie :
```json
{"ts":"2026-12-26T17:00:00.123Z","action":"modifie","chemin":"/home/exemple/.ssh/config","type":"fichier","champs":["contenu","droits"],"droits_avant":"0600","droits":"0644"}
```
`champs` vaut `contenu`, `taille`, `droits`, `proprietaire`, `groupe`, `cible`, `type` ou `lisible`. Le journal est lisible par moi seul, et tourne à 10 Mo (`.1`). Il ne contient ni contenu ni empreinte : l'empreinte d'un secret très court se devine en essayant tout. gardien le refuse dans un dossier surveillé, sinon chaque ligne écrite serait un changement.

## Sécurité
- **Lecture seule** sur ce qui est surveillé, et le contenu d'un fichier n'est jamais affiché ni gardé.
- **Les liens symboliques ne sont pas suivis** : c'est leur cible qui est notée.
- **Course entre vérifier et lire** : gardien descend de dossier ouvert en dossier ouvert, vérifie qu'il lit bien le fichier qu'il a vu, et que rien n'a bougé pendant la lecture. Un test échange fichiers et liens pendant deux secondes pour le prouver.
- **Rien n'est ignoré en silence** : un fichier illisible, trop gros (plus de 1 Gio) ou qui change sans arrêt est signalé.
- **Travail borné** : 500 000 fichiers et 20 Gio lus par chemin de la liste (un dossier inondé ne prive pas les autres), et jamais bloqué devant un tube posé à la place d'un dossier. Ce qui dépasse est signalé.
- **Noms hostiles** : retours à la ligne, codes de terminal et octets non UTF-8 sont échappés.

## Limites
- **Celui qui a mon compte peut réécrire la référence**, ou arrêter gardien. Rien ne l'en empêche sans root, mais il laisse des traces :
  - en marche, gardien surveille aussi sa référence et signale qu'elle a changé ;
  - à chaque démarrage, il écrit l'empreinte de la référence dans le journal du système, comme chaque changement. Mon compte peut lire ce journal, pas le réécrire. Une empreinte différente sans que j'aie refait la référence, c'est quelqu'un d'autre : `journalctl --user -u gardien | grep référence`.
  - Un attaquant qui devient root efface tout ça. Garder l'empreinte ailleurs que sur ce PC reste la seule vraie preuve : `reference.sh` l'affiche, je la note sur mon téléphone, et `bash scripts/reference.sh EMPREINTE` la compare (option `-attendue`). Avec une autre référence, gardien ne compare rien et sort en erreur (code 2). Ne pas l'écrire dans le service : celui qui refait la référence changerait aussi le service. Et un gardien remplacé dirait ce qu'il veut : en cas de doute, `sha256sum` depuis un système démarré sur une clé USB.
  - le signe de vie s'arrête avec lui. Mais le journal est à mon compte : un attaquant qui y est entré peut continuer à écrire de faux signes. Le signe montre une panne ou un arrêt simple, pas un attaquant qui l'imite.
- **La photo doit être prise sur un PC sain** : ce qui est déjà modifié devient la norme.
- **Un changement annulé en moins d'une seconde** peut passer inaperçu avec `-suivre`, ou entre deux lancements sans lui.
- **Un attaquant qui change des milliers de fichiers** peut faire tourner le journal et en effacer le début (20 Mo gardés). C'est bruyant, mais la première ligne peut se perdre.
- **Les tâches cron des comptes** sont dans `/var/spool/cron`, que seul root peut lire. Mis dans la liste, ce dossier serait dit « illisible » à chaque démarrage, sans rien surveiller. Les tâches du système (`/etc/cron.*`) sont lisibles : elles sont dans `exemples/chemins.txt`.
- **Une mise à jour du système** change les modules PAM et parfois `/etc/pam.d` : gardien le dit, et la référence est à refaire.
- Pas surveillés : les ACL, les attributs étendus (dont les capacités posées par `setcap`), les dates.
- **En service, root et les autres comptes se confondent** : vu de son isolement, tout ce qui n'est pas à moi appartient au compte 65534. Un fichier de root donné à un autre compte ne se voit donc pas. La référence est prise dans le même isolement, sinon chaque fichier de root semblerait changé.
- Il tourne avec mes droits : ce que je ne peux pas lire est signalé « illisible », pas vérifié.

## Tests
```sh
bash scripts/go.sh sh -c 'gofmt -l . && go vet ./... && CGO_ENABLED=1 go test -race -count=1 ./...'
bash scripts/go.sh bash scripts/mutations.sh   # casse le code exprès : un test doit le voir à chaque fois
bash scripts/test-service.sh                   # installe pour de vrai, à part, avec des fichiers témoins (il faut systemd)
python3 scripts/chiffres.py --essai            # le calcul des chiffres du README, sur un faux journal
```
Les tests ne travaillent que sur des dossiers temporaires, dans un conteneur qui ne voit que ce dépôt.
