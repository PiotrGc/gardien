# gardien

Il dit quand un fichier sensible de mon PC change : clés SSH, services systemd, configuration du shell. Écrit en Go, avec la bibliothèque standard seulement. Projet d'apprentissage, à côté de [sonde](https://github.com/PiotrGc/sonde), mon mini-SIEM, qui surveille les journaux.

Le principe est celui de Tripwire et d'AIDE : une **photo de référence** (empreinte SHA-256, droits, propriétaire, taille), puis des comparaisons avec elle.

## Utilisation
```sh
bash scripts/go.sh go build -trimpath -ldflags="-s -w" -o gardien .

./gardien -liste chemins.txt -photo reference.json   # une fois, sur un PC sain (modèle : exemples/chemins.txt)
./gardien -comparer reference.json                   # ce qui a changé depuis
./gardien -comparer reference.json -journal gardien.log   # et une ligne JSON par changement
./gardien -comparer reference.json -journal gardien.log -suivre   # sans s'arrêter (Ctrl+C)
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

### Le journal
Une ligne JSON par changement, que sonde pourra lire :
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
- **Celui qui a mon compte peut réécrire la référence**, ou arrêter gardien. Une référence que d'autres comptes possèdent ou peuvent modifier est refusée, mais ça n'arrête pas un attaquant qui est déjà moi. Parade à la main : garder `sha256sum reference.json` ailleurs que sur ce PC.
- **La photo doit être prise sur un PC sain** : ce qui est déjà modifié devient la norme.
- **Un changement annulé en moins d'une seconde** peut passer inaperçu avec `-suivre`, ou entre deux lancements sans lui.
- **Un attaquant qui change des milliers de fichiers** peut faire tourner le journal et en effacer le début (20 Mo gardés). C'est bruyant, mais la première ligne peut se perdre.
- Pas surveillés : les ACL, les attributs étendus (dont les capacités posées par `setcap`), les dates.
- Il tourne avec mes droits : ce que je ne peux pas lire est signalé « illisible », pas vérifié.

## Tests
```sh
bash scripts/go.sh sh -c 'gofmt -l . && go vet ./... && CGO_ENABLED=1 go test -race -count=1 ./...'
bash scripts/go.sh bash scripts/mutations.sh
```
Les tests ne travaillent que sur des dossiers temporaires, dans un conteneur qui ne voit que ce dépôt.
