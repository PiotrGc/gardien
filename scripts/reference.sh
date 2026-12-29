#!/usr/bin/env bash
# Prend une nouvelle référence, après un changement VOULU. Il montre d'abord ce qui a changé et demande de confirmer :
# accepter sans regarder ferait d'une porte dérobée la nouvelle norme. L'ancienne référence est gardée (.ancienne).
# Lancer :  bash scripts/reference.sh             (installer.sh l'appelle aussi, pour la première)
#           bash scripts/reference.sh EMPREINTE   ne refait rien : vérifie que la référence est bien celle dont j'ai noté
#                                                 l'empreinte ailleurs, puis lui compare le disque.
source "$(dirname "$0")/service.sh"
[ -f "$unite" ] || { echo "gardien n'est pas installé : bash scripts/installer.sh"; exit 1; }

# L'isolement du service, lu dans son unité. Seul le dossier de configuration y est ouvert en écriture.
options=()
while read -r ligne; do options+=(-p "$ligne"); done \
  < <(sed -n '/^# --- isolement/,/^# --- fin/{/^[A-Z]/p}' "$unite")
[ "${#options[@]}" -ge 10 ] || { echo "Isolement introuvable dans $unite."; exit 1; }

isole=(systemd-run --user --wait --pipe --collect --quiet "${options[@]}" -p UMask=0077)

# Vérifier aussi se fait dans l'isolement : depuis le terminal, chaque fichier de root semblerait avoir changé de
# propriétaire. Une empreinte vide est transmise telle quelle : c'est gardien qui la refuse.
if [ $# -gt 0 ]; then
  code=0; "${isole[@]}" "$binaire" -comparer "$config/reference.json" -attendue "$1" || code=$?
  [ $code -ne 0 ] || echo "La référence est bien celle attendue, et rien n'a changé depuis."
  exit $code
fi

# 1. La nouvelle photo, à côté : tant que rien n'est accepté, la référence en service ne bouge pas.
nouvelle=$config/nouvelle.json
rm -f "$nouvelle"
trap 'rm -f "$nouvelle"' EXIT
"${isole[@]}" -p "ReadWritePaths=$config" "$binaire" -liste "$config/chemins.txt" -photo "$nouvelle" || true
# Le code de sortie ne suffit pas : systemd-run rend 1 aussi bien pour « fichier illisible » que pour « rien lancé ».
# C'est la photo qui compte : gardien ne l'écrit qu'en entier, et la relire vérifie qu'elle est bonne.
"$binaire" -comparer "$nouvelle" -avec "$nouvelle" > /dev/null || [ $? -eq 1 ] \
  || { echo "La photo a échoué : référence inchangée."; exit 1; }

# 2. Ce qui est montré est CETTE photo, pas le disque : ce qui change pendant que je lis n'y entre pas, et gardien le
# signalera au redémarrage.
if [ -f "$config/reference.json" ]; then
  echo "Ce que la nouvelle référence change :"
  code=0; "$binaire" -comparer "$config/reference.json" -avec "$nouvelle" || code=$?
  case $code in
    0) echo "(rien)" ;;
    1) read -rp "Tous ces changements sont-ils voulus ? (oui/non) " reponse
       [ "$reponse" = oui ] || { echo "Référence inchangée."; exit 1; } ;;
    *) echo "Comparaison impossible : référence inchangée."; exit 1 ;;
  esac
  mv "$config/reference.json" "$config/reference.json.ancienne"
fi

# 3. La même photo devient la référence.
mv "$nouvelle" "$config/reference.json"
echo "Référence : $(sha256sum "$config/reference.json" | cut -d' ' -f1)"
echo "Cette empreinte est à garder ailleurs que sur ce PC (téléphone, papier). Pour la vérifier plus tard :"
echo "  bash $PWD/scripts/reference.sh EMPREINTE"
systemctl --user reset-failed "$nom" 2>/dev/null || true
systemctl --user restart "$nom"
