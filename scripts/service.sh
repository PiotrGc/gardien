# Les chemins communs à installer.sh, reference.sh et desinstaller.sh, qui chargent ce fichier (« source »).
# Rien ici ne demande sudo : tout est dans mon dossier personnel.
#
# GARDIEN_ESSAI=<dossier vide> : installation d'essai (scripts/test-service.sh). Tout va dans ce dossier, sous le nom
# « gardien-essai », avec une unité en mémoire qui disparaît au redémarrage. La vraie installation n'est pas touchée.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
[ "$(id -u)" -ne 0 ] || { echo "À lancer sous mon compte, pas en root."; exit 1; }

if [ -n "${GARDIEN_ESSAI:-}" ]; then
  nom=gardien-essai base=$(realpath "$GARDIEN_ESSAI") unites=$XDG_RUNTIME_DIR/systemd/user duree=--runtime
else
  nom=gardien base=$HOME unites=$HOME/.config/systemd/user duree=
fi
unite=$unites/$nom.service
binaire=$base/.local/bin/gardien
config=$base/.config/gardien
journal=$HOME/.local/state/$nom/gardien.log
