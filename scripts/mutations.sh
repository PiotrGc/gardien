#!/usr/bin/env bash
# Tests de mutation à la main : on casse exprès une règle, et au moins un test doit échouer. Une mutation
# qui « survit » montre un test qui manque. Même méthode que les dépôts sonde et racine.
# Chaque mutation travaille sur sa propre COPIE du code : les fichiers du dépôt ne sont jamais modifiés.
# Lancer depuis la racine du dépôt :  bash scripts/go.sh bash scripts/mutations.sh [V0.1]
# Le code de sortie est le nombre de mutations qui survivent ou ne compilent pas.
set -u
seule=${1:-} partie="" numero=0
dossier=$(mktemp -d) || exit 1

# une NOM FICHIER ANCIEN NOUVEAU PAQUET COPIE : applique la mutation dans sa copie, et écrit le verdict.
une() {
  mkdir "$6" && cp -r go.mod ./*.go internal "$6" && cd "$6" || return
  n=$(grep -cF -- "$3" "$2")
  if [ "$n" != "1" ]; then echo "MOTIF INTROUVABLE ($n fois) : $1"; return; fi
  # Remplacement littéral, sans regex : les motifs passent par l'environnement (awk -v interpréterait les \).
  cp "$2" "$6.orig"
  A="$3" B="$4" awk '{ a = ENVIRON["A"]; b = ENVIRON["B"]; i = index($0, a); if (i) $0 = substr($0, 1, i-1) b substr($0, i+length(a)); print }' "$6.orig" > "$2"
  if cmp -s "$2" "$6.orig"; then echo "PAS APPLIQUÉE : $1"; return; fi
  # Une mutation qui ne compile pas ne prouve rien : signalée, pas comptée comme détectée.
  if ! go test -count=1 -run '^$' "$5" >/dev/null 2>&1; then echo "NE COMPILE PAS : $1"
  # -timeout : une mutation peut créer une boucle sans fin. Le test échoue alors, donc elle est détectée.
  elif go test -count=1 -timeout 30s "$5" >/dev/null 2>&1; then echo "SURVIT     : $1"
  else echo "DÉTECTÉE   : $1"; fi
}

# muter NOM FICHIER ANCIEN NOUVEAU PAQUET : en arrière-plan, six à la fois.
muter() {
  if [ -n "$seule" ] && [ "$seule" != "$partie" ]; then return; fi
  while [ "$(jobs -rp | wc -l)" -ge 6 ]; do wait -n; done
  numero=$((numero + 1))
  ( une "$@" "$dossier/$numero" ) > "$dossier/$numero.verdict" 2>&1 &
}

# ---------- V0.0 : photo et comparaison ----------
partie=V0.0
M=./internal/photo/
F=internal/photo/photo.go
muter "fichier échangé pas vu" $F 'if ouvert, err := f.Stat(); err != nil || !os.SameFile(vu, ouvert) {' 'if ouvert, err := f.Stat(); err != nil || ouvert == nil {' $M
muter "dossier échangé pas vu" $F 'if ouvert, err := sous.Stat("."); err != nil || !os.SameFile(vu, ouvert) {' 'if ouvert, err := sous.Stat("."); err != nil || ouvert == nil {' $M
muter "changement pendant la lecture pas vu" $F 'n != vu.Size() || apres.Sys().(*syscall.Stat_t).Ctim != vu.Sys().(*syscall.Stat_t).Ctim' 'n != vu.Size() || apres == nil' $M
muter "erreur oubliée" $F 'e.Erreur = raison(err)' '_ = raison(err)' $M
muter "gros fichier lu" $F 'if vu.Size() > maxTaille {' 'if false {' $M
muter "setuid ignoré" $F 'st.Mode&0o7777' 'st.Mode&0o777' $M
muter "nom affiché tel quel" $F 'return q[1 : len(q)-1]' '_ = q; return nom' $M
muter "bloqué devant un tube" $F 'const seulementDossier = "/."' 'const seulementDossier = ""' $M
muter "total lu sans limite" $F 'if vu.Size() > v.reste {' 'if false {' $M
muter "total pas décompté" $F 'v.reste -= n' '_ = n' $M
muter "chemin trop long gardé" $F 'if len(chemin)+1+len(n) > maxChemin {' 'if false {' $M
F=internal/photo/comparer.go
muter "dossier fermé : fausses suppressions" $F 'if cache(chemin, apres) {' 'if false {' $M
muter "dernier état connu perdu" $F 'apres[chemin] = a' '_ = a' $M
muter "illisible comme avant : tu" $F 'case b.Erreur != "" &&' 'case b.Erreur != "" && a != b &&' $M
muter "contenu pas comparé" $F 'a.SHA256 != b.SHA256' 'false' $M
muter "droits pas comparés" $F 'a.Droits != b.Droits' 'false' $M
muter "propriétaire pas comparé" $F 'a.UID != b.UID' 'false' $M
F=internal/photo/reference.go
muter "référence écrasée" $F 'os.O_CREATE|os.O_EXCL' 'os.O_CREATE' $M
muter "référence lisible par tous" $F '0o600)' '0o644)' $M
muter "référence modifiable par d'autres acceptée" $F 'if info.Mode().Perm()&0o022 != 0 {' 'if false {' $M
muter "référence d'un autre compte acceptée" $F 'return uid == 0 || uid == uint32(os.Geteuid())' 'return true || uid == 0' $M
muter "autre format accepté" $F 'r.Format != format ||' 'false ||' $M
muter "« / » accepté" $F '|| filepath.Clean(chemin) == "/"' '|| false' $M
M=.
F=main.go
muter "changement sans code de sortie" $F 'if len(changements) > 0 {' 'if false {' $M
muter "photo incomplète sans code" $F 'code = aRegarder' '_ = aRegarder' $M

# ---------- V0.1 : le journal ----------
partie=V0.1
M=.
F=journal.go
muter "journal lisible par tous" $F '0o600' '0o644' $M
muter "journal sans limite" $F 'j.taille+int64(len(texte)) > j.maxOctets {' 'false {' $M
muter "taille d'un journal repris oubliée" $F 'f, info.Size()}, nil' 'f, 0*info.Size()}, nil' $M
muter "chemin géant pas coupé" $F 'if len(chemin) <= maxChemin {' 'if true {' $M
muter "journal accepté dans un dossier surveillé" $F 'reel == s || strings.HasPrefix(reel, s+"/")' 'reel == s' $M
muter "journal refusé dans un dossier voisin" $F 'strings.HasPrefix(reel, s+"/")' 'strings.HasPrefix(reel, s)' $M
muter "liens du parent pas suivis" $F 'filepath.EvalSymlinks(filepath.Dir(chemin))' 'filepath.Abs(filepath.Dir(chemin))' $M
muter "état après pour une suppression" $F 'etat = c.Avant //' '_ = c.Avant //' $M
F=main.go
muter "panne du journal tue" $F 'if err := j.ecrire(c); err != nil {' 'if err := j.ecrire(c); err != nil && false {' $M

wait
cat "$dossier"/*.verdict
problemes=$(cat "$dossier"/*.verdict | grep -vc '^DÉTECTÉE')
echo "Mutations à revoir : $problemes"
exit "$problemes"
