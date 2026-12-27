#!/usr/bin/env bash
# Prend une nouvelle référence, après un changement VOULU. Il montre d'abord ce qui a changé et demande de confirmer :
# accepter sans regarder ferait d'une porte dérobée la nouvelle norme. L'ancienne référence est gardée (.ancienne).
# Lancer :  bash scripts/reference.sh        (installer.sh l'appelle aussi, pour la première)
source "$(dirname "$0")/service.sh"
[ -f "$unite" ] || { echo "gardien n'est pas installé : bash scripts/installer.sh"; exit 1; }

# isole CODES COMMANDE… : lance une commande dans l'isolement du service, lu dans son unité. Seul le dossier de
# configuration y est ouvert en écriture. CODES : les codes de sortie acceptés.
isole() {
  local codes=$1 options=() code=0; shift
  while read -r ligne; do options+=(-p "$ligne"); done \
    < <(sed -n '/^# --- isolement/,/^# --- fin/{/^[A-Z]/p}' "$unite")
  [ "${#options[@]}" -ge 10 ] || { echo "Isolement introuvable dans $unite."; exit 1; }
  systemd-run --user --wait --pipe --collect --quiet "${options[@]}" -p UMask=0077 -p "ReadWritePaths=$config" "$@" || code=$?
  [[ " $codes " == *" $code "* ]] || { echo "gardien a échoué (code $code)."; exit 1; }
}

if [ -f "$config/reference.json" ]; then
  echo "Changements depuis la référence actuelle :"
  isole "0 1" "$binaire" -comparer "$config/reference.json"
  read -rp "Tous ces changements sont-ils voulus ? (oui/non) " reponse
  [ "$reponse" = oui ] || { echo "Référence inchangée."; exit 1; }
fi
# La nouvelle est prise à côté, puis mise en place : s'il y a une erreur, l'ancienne n'a pas bougé.
rm -f "$config/nouvelle.json"
isole "0 1" "$binaire" -liste "$config/chemins.txt" -photo "$config/nouvelle.json"
[ ! -f "$config/reference.json" ] || mv "$config/reference.json" "$config/reference.json.ancienne"
mv "$config/nouvelle.json" "$config/reference.json"
echo "Référence : $(sha256sum "$config/reference.json" | cut -d' ' -f1)"
echo "Cette empreinte est à garder ailleurs que sur ce PC."
systemctl --user reset-failed "$nom" 2>/dev/null || true
systemctl --user restart "$nom"
