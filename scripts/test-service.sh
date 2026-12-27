#!/usr/bin/env bash
# Essaie l'installation pour de vrai, sous systemd, sans toucher à la vraie : dossier temporaire, unité temporaire
# « gardien-essai », fichiers témoins. Tout est enlevé à la fin, même après un échec.
# Lancer :  bash scripts/test-service.sh     (il faut une session systemd : pas en CI)
set -uo pipefail
cd "$(dirname "$0")/.."
export GARDIEN_ESSAI; GARDIEN_ESSAI=$(mktemp -d "$HOME/.cache/gardien-essai.XXXXXX") # pas /tmp : PrivateTmp le cache
etat=$HOME/.local/state/gardien-essai j=$HOME/.local/state/gardien-essai/gardien.log echecs=0
# Un dossier du même nom dans ~/.config, comme dans la vraie installation : c'est lui qui trompe systemd (voir installer.sh).
leurre=$HOME/.config/gardien-essai
for d in "$etat" "$leurre"; do [ ! -e "$d" ] || { echo "$d existe déjà : le regarder et l'enlever d'abord."; exit 1; }; done
mkdir "$leurre"
nettoyer() { bash scripts/desinstaller.sh >/dev/null; rm -rf "$GARDIEN_ESSAI" "$etat"; rm -rf "$leurre"; }
trap nettoyer EXIT

verifier() { if [ "$2" -eq 0 ]; then echo "ok     $1"; else echo "ÉCHEC  $1"; echecs=$((echecs + 1)); fi; }
# attendre MOTIF FICHIER : jusqu'à 10 secondes.
attendre() { for _ in $(seq 100); do grep -qF -- "$1" "$2" 2>/dev/null && return 0; sleep 0.1; done; return 1; }
etat_service() { systemctl --user show gardien-essai -p "$1" --value; }

t=$GARDIEN_ESSAI/temoins; mkdir "$t"; echo a > "$t/cle"
printf '%s\n' "$t" /etc/passwd "$GARDIEN_ESSAI/absent" > "$GARDIEN_ESSAI/liste"
ln -s "$leurre" "$etat"
bash scripts/installer.sh "$GARDIEN_ESSAI/liste" > "$GARDIEN_ESSAI/sortie" 2>&1; [ $? -eq 1 ] && grep -q "est un lien" "$GARDIEN_ESSAI/sortie"
verifier "dossier du journal déjà remplacé par un lien : refusé" $?
bash scripts/desinstaller.sh > /dev/null; unlink "$etat"
bash scripts/installer.sh "$GARDIEN_ESSAI/liste" > "$GARDIEN_ESSAI/sortie" 2>&1
verifier "installé et en marche" $?
[ -d "$etat" ] && [ ! -L "$etat" ] && [ -z "$(ls "$leurre")" ]; verifier "journal dans son propre dossier, pas dans ~/.config" $?
[ ! -s "$j" ]; verifier "aucune fausse alerte au démarrage (/etc/passwd compris)" $?
[ "$(stat -c %a "$j") $(stat -c %a "$etat")" = "600 700" ]; verifier "journal en 600, dans un dossier en 700" $?

echo b > "$t/cle"; attendre '"action":"modifie"' "$j"; verifier "fichier témoin modifié : dans le journal" $?
ln -s /etc/shadow "$t/lien"; attendre '"cible":"/etc/shadow"' "$j"; verifier "lien ajouté : dans le journal" $?
touch "$GARDIEN_ESSAI/absent"; attendre "/absent" "$j"; verifier "chemin absent apparu : dans le journal" $?

pid=$(etat_service MainPID)
grep -q '^NoNewPrivs:.1' "/proc/$pid/status" && grep -q '^Seccomp:.2' "/proc/$pid/status"; verifier "aucun nouveau droit, appels système filtrés" $?
[ "$(readlink "/proc/$pid/ns/net")" != "$(readlink /proc/self/ns/net)" ]; verifier "sans réseau" $?
[ "$(etat_service MemoryMax)" = 268435456 ]; verifier "mémoire bornée à 256 Mo" $?

avant=$(wc -l < "$j")
echo non | bash scripts/reference.sh > /dev/null; [ $? -eq 1 ] && [ ! -e "$GARDIEN_ESSAI/.config/gardien/reference.json.ancienne" ]
verifier "référence refusée : rien ne change" $?
# Pendant que la question attend, le témoin change encore : ce changement-là n'a pas été montré.
{ sleep 3; echo c > "$t/cle"; echo oui; } | bash scripts/reference.sh > "$GARDIEN_ESSAI/sortie" 2>&1; code=$?
[ $code -eq 0 ] && grep -q "/cle (contenu)" "$GARDIEN_ESSAI/sortie"; verifier "référence refaite, après avoir montré les changements" $?
sleep 2; tail -n +$((avant + 1)) "$j" > "$GARDIEN_ESSAI/apres"
[ "$(etat_service ActiveState)" = active ] && tail -1 "$GARDIEN_ESSAI/apres" | grep -q '/cle"'
verifier "relancé, et le changement fait pendant la question est signalé" $?
! grep -vE '/(reference.json|cle)"' "$GARDIEN_ESSAI/apres" | grep -q .; verifier "rien d'autre : aucune fausse alerte" $?

sed -i '/absent/d' "$GARDIEN_ESSAI/.config/gardien/chemins.txt"
echo non | bash scripts/reference.sh > "$GARDIEN_ESSAI/sortie"; grep -q "plus surveillé : .*/absent" "$GARDIEN_ESSAI/sortie"; verifier "chemin retiré de la liste : montré avant d'accepter" $?
cp "$GARDIEN_ESSAI/.config/gardien/reference.json" "$GARDIEN_ESSAI/copie"
echo relatif > "$GARDIEN_ESSAI/.config/gardien/chemins.txt"
echo oui | bash scripts/reference.sh > /dev/null 2>&1; [ $? -eq 1 ] && cmp -s "$GARDIEN_ESSAI/copie" "$GARDIEN_ESSAI/.config/gardien/reference.json"
verifier "photo impossible : la référence reste celle d'avant" $?

kill -9 "$(etat_service MainPID)"; sleep 12; [ "$(etat_service ActiveState)" = active ]; verifier "tué : relancé tout seul" $?
systemctl --user stop gardien-essai; systemctl --user --failed --plain --no-legend | grep -q gardien-essai
verifier "arrêté à la main : visible dans « systemctl --user --failed »" $?
bash scripts/desinstaller.sh > /dev/null; [ "$(etat_service LoadState)" = not-found ] && [ ! -e "$GARDIEN_ESSAI/.local/bin/gardien" ] && [ -s "$j" ]
verifier "désinstallé, et le journal est resté" $?
echo "Échecs : $echecs"; exit "$echecs"
