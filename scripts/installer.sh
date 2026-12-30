#!/usr/bin/env bash
# Installe gardien comme service de mon compte, sans sudo. À lancer sur un PC sain.
# Lancer :  bash scripts/installer.sh chemins.txt     (modèle : exemples/chemins.txt)
# Mettre à jour :  bash scripts/installer.sh     (garde la liste en service ; avec une liste, elle la remplace)
# La référence n'est refaite que si je l'accepte. Enlever :  bash scripts/desinstaller.sh
liste=
[ $# -eq 0 ] || liste=$(realpath -- "$1") || exit 1
source "$(dirname "$0")/service.sh"
liste=${liste:-$config/chemins.txt}
[ -f "$liste" ] || { echo "Il faut la liste des chemins à surveiller : bash scripts/installer.sh chemins.txt"; exit 1; }

# Ce qui s'installe est ce qui se trouve dans ce dossier. Une branche pas finie y reste facilement après un travail : la
# version est donc dite, et tout ce qui n'est pas main sans modification demande un « oui ». Personne pour répondre = non.
branche=$(git branch --show-current 2>/dev/null) || branche=
modifs=$(git status --porcelain 2>&1) || modifs="état du dépôt inconnu"
echo "À installer : gardien $(sed -n 's/^const version = "\(.*\)"/\1/p' main.go), branche ${branche:-(aucune)}, commit $(git describe --always --tags 2>/dev/null || echo inconnu)"
# L'essai (test-service.sh) installe n'importe quelle branche, sauf quand c'est cette question qu'il essaie.
if { [ "$nom" = gardien ] || [ -n "${GARDIEN_QUESTION:-}" ]; } && { [ "$branche" != main ] || [ -n "$modifs" ]; }; then
  echo "ATTENTION : ce n'est pas la branche main, ou elle a des modifications.${modifs:+$'\n'$modifs}"
  read -rp "Installer quand même ? (oui/non) " reponse || true
  [ "$reponse" = oui ] || { echo "Rien n'est installé. Pour la version finie : git switch main"; exit 1; }
fi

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
[ "$liste" -ef "$config/chemins.txt" ] || install -m 600 "$liste" "$config/chemins.txt"
if [ "$nom" = gardien ]; then
  install -m 644 systemd/gardien.service "$unite"
else # essai : les mêmes lignes, avec les chemins du dossier d'essai
  sed "s|%h|$base|g; s|%S/gardien|%S/$nom|; s|^StateDirectory=gardien|StateDirectory=$nom|" systemd/gardien.service > "$unite"
fi
systemctl --user daemon-reload
# Activé AVANT la photo : le lien créé par « enable » est dans un dossier surveillé, il doit être dans la référence.
systemctl --user enable $duree --quiet "$nom"
if ! bash scripts/reference.sh; then
  # Refusée, ou personne pour répondre : le programme est déjà remplacé, il doit donc tourner, avec l'ancienne référence.
  [ -f "$config/reference.json" ] || exit 1
  echo "L'ancienne référence est gardée. Jusqu'à « bash scripts/reference.sh », gardien signalera ce qui a changé depuis, lui-même compris."
  systemctl --user reset-failed "$nom" 2>/dev/null || true
  systemctl --user restart "$nom"
fi

sleep 2
systemctl --user is-active --quiet "$nom" || { echo "Le service ne tourne pas : journalctl --user -u $nom"; exit 1; }
echo "En service. Journal : $journal"
