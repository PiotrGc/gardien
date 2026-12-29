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
muter "empreinte d'autres octets" $F 'sha256.Sum256(texte)' 'sha256.Sum256(texte[1:])' $M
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
muter "panne du journal tue" $F 'if err := r.j.ecrire(c); err != nil {' 'if err := r.j.ecrire(c); err != nil && false {' $M
F=journal.go
muter "lien suivi pour le journal" $F '|syscall.O_NOFOLLOW|' '|' $M
muter "journal ouvert aux autres accepté" $F 'info.Mode().Perm()&0o077 != 0' 'false' $M
muter "périphérique pris pour journal" $F '!info.Mode().IsRegular() ||' 'false ||' $M

# ---------- V0.2 : la surveillance en continu ----------
partie=V0.2
M=./internal/reveil/
F=internal/reveil/reveil.go
muter "débordement ignoré" $F 'case m&syscall.IN_Q_OVERFLOW != 0:' 'case false:' $M
M=./internal/photo/
F=internal/photo/photo.go
muter "un dossier inondé prive les autres" $F 'if v.vus++; v.vus > maxEntrees {' 'if v.vus++; len(v.etats) >= maxEntrees {' $M
muter "dossier inondé lu en entier" $F 'if v.vus++; v.vus > maxEntrees {' 'if v.vus++; false {' $M
muter "états recopiés sans limite" internal/photo/comparer.go 'if len(apres) < maxEntrees {' 'if true {' $M
M=.
muter "illisible modifié : tu" $F 'e.Ctime = ctime.Nano()' '_ = ctime.Nano()' $M
muter "tué par une sortie coupée" main.go 'signal.Ignore(syscall.SIGPIPE)' '_ = syscall.SIGPIPE' $M
muter "état oublié en silence" internal/photo/comparer.go 'Action: Illisible, Avant: a, Apres: Etat{Type: a.Type, Erreur: "perdu de vue"}' 'Action: Supprime, Avant: a' ./internal/photo/
muter "sortie fermée tue" main.go 'return errSortie' 'return nil' $M
M=./internal/reveil/
F=internal/reveil/reveil.go
# Pas de mutation sur « delete(r.noms, wd) » : le noyau ne redonne pas un numéro, l'oublier ne libère que la mémoire.
muter "tous les noms du parent comptent" $F 'noms == nil || nom == "" || noms[nom])' 'noms == nil || nom == "" || noms[nom] || true)' $M
muter "second nom oublié" $F 'noms[nom] = true' '_ = nom' $M
muter "lien suivi" $F 'masque|syscall.IN_DONT_FOLLOW' 'masque' $M
muter "droits pas surveillés" $F 'syscall.IN_ATTRIB |' '0 |' $M
muter "pas de réveil" $F 'if r.compte(tampon[:n]) {' 'if r.compte(tampon[:n]) && false {' $M
M=.
F=suivi.go
muter "pas de contrôle périodique" $F 'time.NewTicker(periode)' 'time.NewTicker(periode + time.Hour)' $M
muter "illisible répété" $F 'if premier || c.Avant != c.Apres {' 'if true {' $M
muter "comparé toujours à la référence" $F 'avant = apres' '_ = apres' $M
muter "nouveaux dossiers pas surveillés" $F 'if e.Type != photo.Dossier {' 'if e.Type != "" {' $M
muter "chemin absent pas attendu" $F 'p.noter(filepath.Dir(c))(p.rev.Nom(filepath.Dir(c), filepath.Base(c)))' 'p.noter(filepath.Dir(c))(false, nil)' $M
muter "prévenu à chaque tour" $F 'p.dits[dossier] = true' '_ = p.dits' $M
muter "panne du journal tue" $F 'if err := r.ecrire(nouveaux); err != nil {' 'if err := r.ecrire(nouveaux); err != nil && ctx.Err() != nil {' $M

# ---------- V0.4 : en service ----------
partie=V0.4
M=.
F=main.go
muter "référence pas surveillée" $F 'chemins = append(chemins, reelle)' '_ = append(chemins, reelle)' $M
muter "référence signalée comme neuve" $F 'avant[photo.Lisible(reelle)] = e' '_ = e' $M
muter "liste différente : code 0" $F 'if listeChange || len(changements) > 0 {' 'if listeChange && false || len(changements) > 0 {' $M
muter "chemin retiré de la liste : tu" $F 'if !slices.Contains(l.parmi, c) {' 'if !slices.Contains(l.parmi, c) && false {' $M
muter "deux références différentes : code 0" $F 'if listeChange || len(changements) > 0 {' 'if listeChange {' $M

# ---------- V0.5 : la rotation en continu ----------
partie=V0.5
M=.
muter "après la rotation, écrit dans l'ancien" journal.go '*j = *neuf' '_ = neuf' $M

# ---------- V0.6 : l'empreinte gardée ailleurs ----------
partie=V0.6
M=.
F=main.go
muter "empreinte pas vérifiée" $F 'if attendue != nil && *attendue != lue.SHA256 {' 'if attendue != nil && *attendue != *attendue {' $M
muter "empreinte vide ou mal écrite : prise pour une attaque" $F 'case attendue != nil && !empreinteValide' 'case attendue == nil && !empreinteValide' $M
muter "empreinte vide : pas vérifiée" $F 'attendue = &v' 'if v != "" { attendue = &v }' $M
muter "majuscules refusées" $F 'v = strings.ToLower(v)' 'v = strings.TrimPrefix(v, "")' $M

# ---------- V0.7 : le signe de vie ----------
partie=V0.7
M=.
F=suivi.go
muter "aucun signe après le démarrage" $F 'signe = true' 'signe = false' $M
muter "pas de signe au démarrage" $F 'signe := true' 'signe := false' $M
muter "un signe à chaque photo" $F 'signe = false' '_ = signe' $M
muter "le bruit repousse le signe" $F 'case <-controle.C:' 'case <-time.After(periode):' $M
muter "signe perdu en silence" $F 'ajouter(ligneJournal{Action: enVie}); err != nil {' 'ajouter(ligneJournal{Action: enVie}); err != nil && false {' $M
muter "sans journal : plantage" $F 'if signe && r.j != nil {' 'if signe {' $M
muter "chemin vide dans le signe" journal.go 'json:"chemin,omitempty"' 'json:"chemin"' $M

wait
cat "$dossier"/*.verdict
problemes=$(cat "$dossier"/*.verdict | grep -vc '^DÉTECTÉE')
echo "Mutations à revoir : $problemes"
exit "$problemes"
