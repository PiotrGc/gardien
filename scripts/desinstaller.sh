#!/usr/bin/env bash
# Enlève gardien : le service et le programme. La liste, la référence et le journal restent, et leur place est dite :
# ce sont des traces qui peuvent encore servir.
# Lancer :  bash scripts/desinstaller.sh
source "$(dirname "$0")/service.sh"
systemctl --user disable $duree --now --quiet "$nom" 2>/dev/null || true
rm -f "$unite" "$binaire"
systemctl --user daemon-reload
systemctl --user reset-failed "$nom" 2>/dev/null || true # l'arrêt est compté comme un échec (voir l'unité)
echo "gardien est enlevé. Restent : $config et $(dirname "$journal")"
