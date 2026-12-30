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
# Réglage temporaire du service d'essai, posé à la fin. Si ma vraie liste surveille ce dossier, le vrai gardien le dira.
complement=$XDG_RUNTIME_DIR/systemd/user/gardien-essai.service.d
for d in "$etat" "$leurre" "$complement"; do [ ! -e "$d" ] || { echo "$d existe déjà : le regarder et l'enlever d'abord."; exit 1; }; done
mkdir "$leurre"
nettoyer() { bash scripts/desinstaller.sh >/dev/null; rm -rf "$GARDIEN_ESSAI" "$etat"; rm -rf "$leurre" "$complement"; }
trap nettoyer EXIT

verifier() { if [ "$2" -eq 0 ]; then echo "ok     $1"; else echo "ÉCHEC  $1"; echecs=$((echecs + 1)); fi; }
# attendre MOTIF FICHIER : jusqu'à 10 secondes.
attendre() { for _ in $(seq 100); do grep -qF -- "$1" "$2" 2>/dev/null && return 0; sleep 0.1; done; return 1; }
etat_service() { systemctl --user show gardien-essai -p "$1" --value; }

t=$GARDIEN_ESSAI/temoins; mkdir "$t"; echo a > "$t/cle"
printf '%s\n' "$t" /etc/passwd "$GARDIEN_ESSAI/absent" > "$GARDIEN_ESSAI/liste"
# Ce qui s'installe est annoncé. Essayé sur une copie du dépôt, pour y changer de branche sans toucher à celui-ci.
depot=$GARDIEN_ESSAI/depot; cp -a . "$depot"
g() { git -C "$depot" -c user.name=essai -c user.email=essai@exemple.invalid -c commit.gpgsign=false "$@"; }
poser() { GARDIEN_QUESTION=1 bash "$depot/scripts/installer.sh" "$GARDIEN_ESSAI/liste" > "$GARDIEN_ESSAI/sortie" 2>&1; }
g switch -q -C pas-finie; g add -A; g commit -q --allow-empty -m essai
echo non | poser; [ $? -eq 1 ] && grep -q "branche pas-finie" "$GARDIEN_ESSAI/sortie" && [ ! -e "$GARDIEN_ESSAI/.local" ]
verifier "autre branche que main : annoncée, et « non » n'installe rien" $?
poser < /dev/null; [ $? -eq 1 ] && [ ! -e "$GARDIEN_ESSAI/.local" ]; verifier "autre branche, personne pour répondre : rien n'est installé" $?
g switch -q -C main; echo >> "$depot/main.go"
poser < /dev/null; [ $? -eq 1 ] && grep -q "M main.go" "$GARDIEN_ESSAI/sortie" && [ ! -e "$GARDIEN_ESSAI/.local" ]
verifier "main modifiée : la modification est montrée, rien n'est installé" $?
g commit -qam essai
# Le lien piégé, posé ici, arrête l'installation plus loin : la question n'a donc pas été posée.
ln -s "$leurre" "$etat"
poser < /dev/null; [ $? -eq 1 ] && ! grep -q ATTENTION "$GARDIEN_ESSAI/sortie" && grep -q "est un lien" "$GARDIEN_ESSAI/sortie"
verifier "main propre : pas de question" $?
bash scripts/installer.sh "$GARDIEN_ESSAI/liste" > "$GARDIEN_ESSAI/sortie" 2>&1; [ $? -eq 1 ] && grep -q "est un lien" "$GARDIEN_ESSAI/sortie"
verifier "dossier du journal déjà remplacé par un lien : refusé" $?
bash scripts/desinstaller.sh > /dev/null; unlink "$etat"
bash scripts/installer.sh "$GARDIEN_ESSAI/liste" > "$GARDIEN_ESSAI/sortie" 2>&1
verifier "installé et en marche" $?
[ -d "$etat" ] && [ ! -L "$etat" ] && [ -z "$(ls "$leurre")" ]; verifier "journal dans son propre dossier, pas dans ~/.config" $?
[ "$(grep -c '"action":"en_vie"' "$j")" = 1 ] && [ "$(wc -l < "$j")" = 1 ]
verifier "un signe de vie, et aucune fausse alerte au démarrage (/etc/passwd compris)" $?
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
sleep 2; tail -n +$((avant + 1)) "$j" | grep -v '"en_vie"' > "$GARDIEN_ESSAI/apres"
[ "$(etat_service ActiveState)" = active ] && tail -1 "$GARDIEN_ESSAI/apres" | grep -q '/cle"'
verifier "relancé, et le changement fait pendant la question est signalé" $?
! grep -vE '/(reference.json|cle)"' "$GARDIEN_ESSAI/apres" | grep -q .; verifier "rien d'autre : aucune fausse alerte" $?

sed -i '/absent/d' "$GARDIEN_ESSAI/.config/gardien/chemins.txt"
echo non | bash scripts/reference.sh > "$GARDIEN_ESSAI/sortie"; grep -q "plus surveillé : .*/absent" "$GARDIEN_ESSAI/sortie"; verifier "chemin retiré de la liste : montré avant d'accepter" $?
cp "$GARDIEN_ESSAI/.config/gardien/reference.json" "$GARDIEN_ESSAI/copie"
echo relatif > "$GARDIEN_ESSAI/.config/gardien/chemins.txt"
echo oui | bash scripts/reference.sh > /dev/null 2>&1; [ $? -eq 1 ] && cmp -s "$GARDIEN_ESSAI/copie" "$GARDIEN_ESSAI/.config/gardien/reference.json"
verifier "photo impossible : la référence reste celle d'avant" $?

# L'empreinte notée ailleurs. /etc/passwd est à root : hors de l'isolement, il semblerait avoir changé de propriétaire.
r=$GARDIEN_ESSAI/.config/gardien/reference.json empreinte=$(sha256sum "$GARDIEN_ESSAI/.config/gardien/reference.json" | cut -d' ' -f1)
bash scripts/reference.sh "$empreinte" > "$GARDIEN_ESSAI/sortie" 2>&1; [ $? -eq 1 ] && [ "$(grep -c . "$GARDIEN_ESSAI/sortie")" = 1 ] && grep -q "/cle (contenu)" "$GARDIEN_ESSAI/sortie"
verifier "bonne empreinte : le vrai changement, et lui seul" $?
bash scripts/reference.sh "${empreinte//[0-4]/f}" > "$GARDIEN_ESSAI/sortie" 2>&1; [ $? -eq 2 ] && grep -q "n'est PAS celle attendue" "$GARDIEN_ESSAI/sortie"
verifier "autre empreinte : refusée" $?
bash scripts/reference.sh "" > /dev/null 2>&1; [ $? -eq 2 ]; verifier "empreinte vide : refusée" $?

# Mise à jour sans personne pour répondre : la liste, la référence et le journal restent, le nouveau programme tourne.
printf '%s\n' "$t" /etc/passwd "$GARDIEN_ESSAI/absent" > "$GARDIEN_ESSAI/.config/gardien/chemins.txt"
cp "$GARDIEN_ESSAI/.config/gardien/chemins.txt" "$GARDIEN_ESSAI/liste-avant"; cp "$j" "$GARDIEN_ESSAI/journal-avant"; pid=$(etat_service MainPID)
bash scripts/installer.sh < /dev/null > "$GARDIEN_ESSAI/sortie" 2>&1; code=$?
[ $code -eq 0 ] && grep -q "ancienne référence est gardée" "$GARDIEN_ESSAI/sortie" && [ "$(etat_service MainPID)" != "$pid" ] && [ "$(etat_service ActiveState)" = active ]
verifier "mise à jour sans réponse : le nouveau programme tourne" $?
[ "$(sha256sum "$r" | cut -d' ' -f1)" = "$empreinte" ] && cmp -s "$GARDIEN_ESSAI/liste-avant" "$GARDIEN_ESSAI/.config/gardien/chemins.txt" \
  && cmp -s -n "$(stat -c %s "$GARDIEN_ESSAI/journal-avant")" "$GARDIEN_ESSAI/journal-avant" "$j"
verifier "mise à jour : liste, référence et journal gardés" $?

kill -9 "$(etat_service MainPID)"; sleep 12; [ "$(etat_service ActiveState)" = active ]; verifier "tué : relancé tout seul" $?
systemctl --user stop gardien-essai; systemctl --user --failed --plain --no-legend | grep -q gardien-essai
verifier "arrêté à la main : visible dans « systemctl --user --failed »" $?

# Le signe de vie. Un complément le met à une seconde, pour ne pas attendre cinq minutes, et enlève « ExecStop » et
# « Restart » : c'est ce que ferait quelqu'un qui veut arrêter gardien sans aucun message de systemd.
mkdir "$complement"
printf '[Service]\nExecStart=\n%s -periode 1s\nExecStop=\nRestart=no\n' "$(grep '^ExecStart=' "$XDG_RUNTIME_DIR/systemd/user/gardien-essai.service")" > "$complement/essai.conf"
systemctl --user daemon-reload; systemctl --user reset-failed gardien-essai; systemctl --user start gardien-essai
signes() { grep -c '"action":"en_vie"' "$j"; }
# bat : au moins deux signes de plus en 4 secondes. muet : aucun.
bat() { local n; n=$(signes); sleep 4; [ "$(signes)" -ge $((n + 2)) ]; }
muet() { local n; sleep 1; n=$(signes); sleep 4; [ "$(signes)" -eq "$n" ]; }
bat; verifier "en marche : le signe de vie est régulier" $?
pid=$(etat_service MainPID)
kill -STOP "$pid"; muet && [ "$(etat_service ActiveState)" = active ]; verifier "gelé : systemd le croit actif, mais le signe de vie se tait" $?
kill -CONT "$pid"; bat; verifier "dégelé : le signe de vie revient" $?
depuis=$(date '+%F %T'); sleep 1
kill "$pid"; muet; verifier "arrêté sans trace : le signe de vie se tait" $?
[ -z "$(journalctl --user -q --since "$depuis" USER_UNIT=gardien-essai.service _SYSTEMD_USER_UNIT=init.scope -o cat)" ] && [ "$(etat_service ActiveState)" = inactive ]
verifier "et systemd n'en a rien dit : seul ce silence le montre" $?
bash scripts/desinstaller.sh > /dev/null; [ "$(etat_service LoadState)" = not-found ] && [ ! -e "$GARDIEN_ESSAI/.local/bin/gardien" ] && [ -s "$j" ]
verifier "désinstallé, et le journal est resté" $?
echo "Échecs : $echecs"; exit "$echecs"
