#!/usr/bin/env bash
# Installe gardien comme service de mon compte, sans sudo. À lancer sur un PC sain.
# Lancer :  bash scripts/installer.sh chemins.txt     (modèle : exemples/chemins.txt)
# Relancé, il met à jour le programme, le service et la liste. Enlever :  bash scripts/desinstaller.sh
liste=$(realpath -- "${1:?il faut la liste des chemins à surveiller}")
source "$(dirname "$0")/service.sh"

bash scripts/go.sh go build -trimpath -ldflags="-s -w" -o gardien .
mkdir -p "$(dirname "$binaire")" "$unites"
mkdir -p -m 700 "$config"
# Le dossier du journal est créé ici, pas par systemd : s'il manque alors que ~/.config/gardien existe, systemd croit à
# une vieille installation et en fait un LIEN vers ~/.config/gardien. Le service pourrait alors écrire à côté de sa
# référence, justement ce que l'isolement interdit.
etat=$(dirname "$journal")
# « mkdir -p » accepterait un lien déjà là. Refusé plutôt que réparé : il peut contenir un journal à garder.
[ ! -L "$etat" ] || { echo "$etat est un lien vers $(readlink "$etat") : déplacer son journal, enlever le lien, relancer."; exit 1; }
mkdir -p -m 700 "$etat"
# install remplace le fichier au lieu d'écrire dedans : un gardien en marche n'est pas gêné.
install -m 755 gardien "$binaire"
install -m 600 "$liste" "$config/chemins.txt"
if [ "$nom" = gardien ]; then
  install -m 644 systemd/gardien.service "$unite"
else # essai : les mêmes lignes, avec les chemins du dossier d'essai
  sed "s|%h|$base|g; s|%S/gardien|%S/$nom|; s|^StateDirectory=gardien|StateDirectory=$nom|" systemd/gardien.service > "$unite"
fi
systemctl --user daemon-reload
# Activé AVANT la photo : le lien créé par « enable » est dans un dossier surveillé, il doit être dans la référence.
systemctl --user enable $duree --quiet "$nom"
bash scripts/reference.sh

sleep 2
systemctl --user is-active --quiet "$nom" || { echo "Le service ne tourne pas : journalctl --user -u $nom"; exit 1; }
echo "En service. Journal : $journal"
