// Tests de la photo : seulement sur des dossiers temporaires, jamais sur les vrais fichiers du PC.
package photo

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// sha donne l'empreinte attendue d'un contenu, calculée à part.
func sha(contenu string) string {
	s := sha256.Sum256([]byte(contenu))
	return hex.EncodeToString(s[:])
}

// ecrire crée un fichier (et ses dossiers) et rend son chemin.
func ecrire(t *testing.T, chemin, contenu string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(chemin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chemin, []byte(contenu), 0o644); err != nil {
		t.Fatal(err)
	}
	return chemin
}

// doit arrête le test sur une erreur de préparation.
func doit(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// TestPrendre : chaque type de fichier donne le bon état, et un lien n'est jamais suivi.
func TestPrendre(t *testing.T) {
	d := t.TempDir()
	dehors := ecrire(t, filepath.Join(t.TempDir(), "secret"), "secret")
	ecrire(t, filepath.Join(d, "sous", "cle"), "abc")
	doit(t, os.Chmod(filepath.Join(d, "sous", "cle"), 0o755|os.ModeSetuid))
	doit(t, os.Symlink(dehors, filepath.Join(d, "lien")))
	doit(t, os.Symlink(filepath.Dir(dehors), filepath.Join(d, "lien-dossier")))
	doit(t, syscall.Mkfifo(filepath.Join(d, "tube"), 0o600))

	etats := Prendre([]string{d, filepath.Join(d, "absent"), filepath.Join(d, "pas", "la")})
	if e := etats[d+"/sous/cle"]; e.Type != Fichier || e.SHA256 != sha("abc") || e.Taille != 3 || e.Droits != "4755" || e.UID != uint32(os.Getuid()) || e.Erreur != "" {
		t.Errorf("fichier : %+v", e)
	}
	if e := etats[d+"/lien"]; e.Type != Lien || e.Cible != dehors || e.SHA256 != "" {
		t.Errorf("lien : %+v", e)
	}
	if e := etats[d+"/tube"]; e.Type != Special || e.Erreur != "" {
		t.Errorf("tube : %+v", e)
	}
	if etats[d+"/lien-dossier"].Type != Lien || etats[d].Type != Dossier || etats[d+"/sous"].Type != Dossier {
		t.Errorf("dossiers : %+v", etats)
	}
	if len(etats) != 6 {
		t.Errorf("%d états, attendu 6 (rien au bout du lien, rien pour les absents) : %v", len(etats), etats)
	}
}

// TestIllisible : un fichier et un dossier fermés, et un fichier trop gros, sont signalés avec leur raison.
// go.sh retire à root le droit de tout lire ; si ce test échoue ailleurs, c'est qu'il tourne avec ce droit.
func TestIllisible(t *testing.T) {
	d := t.TempDir()
	ecrire(t, filepath.Join(d, "ferme"), "x")
	doit(t, os.Chmod(filepath.Join(d, "ferme"), 0))
	ecrire(t, filepath.Join(d, "dossier", "dedans"), "x")
	doit(t, os.Chmod(filepath.Join(d, "dossier"), 0))
	t.Cleanup(func() { os.Chmod(filepath.Join(d, "dossier"), 0o700) }) // pour que TempDir puisse l'effacer
	ecrire(t, filepath.Join(d, "gros"), "123456")
	ancien := maxTaille
	maxTaille = 5
	t.Cleanup(func() { maxTaille = ancien })

	etats := Prendre([]string{d})
	for nom, attendu := range map[string]string{"ferme": "permission denied", "dossier": "permission denied", "gros": errTropGros.Error()} {
		if e := etats[d+"/"+nom]; e.Erreur != attendu || e.SHA256 != "" {
			t.Errorf("%s : %+v, attendu l'erreur %q", nom, e, attendu)
		}
	}
}

// TestLisible : un nom hostile ne contient plus rien d'actif, deux noms ne se confondent pas, et Reel le retrouve.
func TestLisible(t *testing.T) {
	vus := map[string]string{}
	for _, nom := range []string{"a\nsupprime /etc/passwd", "a\x1b[2J", "a\u202egpj.sh", "a\xff", "a\xfe", "a\ufffd", `a\xff`, `a"b`, "é t"} {
		l := Lisible(nom)
		if strings.ContainsAny(l, "\n\x1b\u202e") {
			t.Errorf("Lisible(%q) = %q : encore actif", nom, l)
		}
		if autre, deja := vus[l]; deja {
			t.Errorf("%q et %q donnent le même texte", nom, autre)
		}
		vus[l] = nom
		if reel, err := Reel(l); err != nil || reel != nom {
			t.Errorf("Reel(%q) = %q, %v", l, reel, err)
		}
	}
	d := t.TempDir()
	ecrire(t, filepath.Join(d, "x\ny"), "abc")
	if e := Prendre([]string{d})[d+`/x\ny`]; e.SHA256 != sha("abc") {
		t.Errorf("fichier au nom hostile : %+v", e)
	}
}

// TestCourse : pendant qu'on photographie, un attaquant échange sans arrêt un fichier et un dossier avec des liens
// vers un secret. Une photo ne doit JAMAIS contenir l'empreinte du secret, ni un fichier de l'autre dossier.
func TestCourse(t *testing.T) {
	d, dehors := t.TempDir(), t.TempDir()
	ecrire(t, filepath.Join(dehors, "secret"), "secret")
	ecrire(t, filepath.Join(d, "vrai-f"), "normal")
	ecrire(t, filepath.Join(d, "vrai-d", "normal"), "normal")
	doit(t, os.Symlink(filepath.Join(dehors, "secret"), filepath.Join(d, "faux-f")))
	doit(t, os.Symlink(dehors, filepath.Join(d, "faux-d")))
	stop, fini := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(fini)
		for {
			select {
			case <-stop:
				return
			default:
			}
			// Trois renommages : les deux noms échangent ce qu'ils désignent.
			for _, x := range []string{"f", "d"} {
				os.Rename(filepath.Join(d, "vrai-"+x), filepath.Join(d, "tmp"))
				os.Rename(filepath.Join(d, "faux-"+x), filepath.Join(d, "vrai-"+x))
				os.Rename(filepath.Join(d, "tmp"), filepath.Join(d, "faux-"+x))
			}
		}
	}()
	photos := 0
	for debut := time.Now(); time.Since(debut) < 2*time.Second; photos++ {
		for chemin, e := range Prendre([]string{d}) {
			if e.SHA256 == sha("secret") || strings.HasSuffix(chemin, "/secret") {
				t.Fatalf("le secret a été lu : %s %+v", chemin, e)
			}
		}
	}
	close(stop)
	<-fini
	if photos < 10 {
		t.Errorf("%d photos seulement : le test ne prouve rien", photos)
	}
}

// TestChangePendantLecture : le contenu change entre le moment où on a vu le fichier et celui où on le lit.
func TestChangePendantLecture(t *testing.T) {
	d := t.TempDir()
	c := ecrire(t, filepath.Join(d, "f"), "avant")
	racine, err := os.OpenRoot(d)
	doit(t, err)
	defer racine.Close()
	vu, err := racine.Lstat("f")
	doit(t, err)
	time.Sleep(20 * time.Millisecond) // l'horloge des dates de fichiers avance par pas de quelques millisecondes
	doit(t, os.WriteFile(c, []byte("apres"), 0o644))
	doit(t, os.Chtimes(c, vu.ModTime(), vu.ModTime())) // l'attaquant remet l'ancienne date de modification
	if h, err := (&visite{reste: 100}).empreinte(racine, "f", vu); h != "" || raison(err) != errChange.Error() {
		t.Errorf("même taille, même mtime, autre contenu : %q, %v", h, err)
	}
}

// TestComparer : chaque sorte de changement, et rien quand rien ne change.
func TestComparer(t *testing.T) {
	base := Etat{Type: Fichier, Droits: "0644", UID: 1, GID: 1, Taille: 3, SHA256: "a"}
	change := func(f func(*Etat)) Etat { e := base; f(&e); return e }
	avant := map[string]Etat{"/z": base, "/a": base, "/b": base, "/c": base, "/d": base, "/e": base, "/f": {Type: Lien, Cible: "x"}, "/m": base, "/i": {Erreur: "non"}}
	apres := map[string]Etat{
		"/z": base,
		"/b": change(func(e *Etat) { e.SHA256, e.Taille = "b", 4 }),
		"/c": change(func(e *Etat) { e.Droits = "4755" }),
		"/d": change(func(e *Etat) { e.UID, e.GID = 0, 0 }),
		"/e": {Type: Lien, Cible: "y"},
		"/f": {Type: Lien, Cible: "y"},
		"/i": {Erreur: "non"},
		"/m": change(func(e *Etat) { e.SHA256 = "b" }),
		"/n": base,
	}
	attendu := []string{
		"supprime  /a",
		"modifie   /b (contenu, taille)",
		"modifie   /c (droits : 0644 → 4755)",
		"modifie   /d (proprietaire, groupe)",
		"modifie   /e (type)",
		"modifie   /f (cible)",
		"illisible /i (non)", // déjà illisible avant : signalé quand même
		"modifie   /m (contenu)",
		"ajoute    /n",
	}
	var obtenu []string
	for _, c := range Comparer(avant, apres) {
		obtenu = append(obtenu, c.String())
	}
	if strings.Join(obtenu, "\n") != strings.Join(attendu, "\n") {
		t.Errorf("obtenu :\n%s\nattendu :\n%s", strings.Join(obtenu, "\n"), strings.Join(attendu, "\n"))
	}
}

// TestDossierFerme : un dossier qui se ferme donne UNE alerte, pas une fausse suppression par fichier ; ce qui a
// changé pendant ce temps se voit quand il se rouvre.
func TestDossierFerme(t *testing.T) {
	f := Etat{Type: Fichier, SHA256: "a"}
	ouvert := map[string]Etat{"/d": {Type: Dossier}, "/d/f": f, "/d/s/g": f, "/dx": f}
	ferme := map[string]Etat{"/d": {Type: Dossier, Erreur: "non"}, "/dx": f}
	if c := Comparer(ouvert, ferme); len(c) != 1 || c[0].Chemin != "/d" || c[0].Action != Illisible {
		t.Fatalf("dossier fermé : %v", c)
	}
	rouvert := map[string]Etat{"/d": {Type: Dossier}, "/d/f": {Type: Fichier, SHA256: "b"}, "/dx": f}
	var actions []string
	for _, c := range Comparer(ferme, rouvert) {
		actions = append(actions, c.Action+" "+c.Chemin)
	}
	if got := strings.Join(actions, ", "); got != "modifie /d, modifie /d/f, supprime /d/s/g" {
		t.Errorf("dossier rouvert : %s", got)
	}
}

// TestReference : relue à l'identique, jamais écrasée, refusée si elle est abîmée ou modifiable par d'autres.
func TestReference(t *testing.T) {
	d := t.TempDir()
	ecrire(t, filepath.Join(d, "x", "a\xff\n"), "abc")
	ref := filepath.Join(d, "ref.json")
	chemins := []string{filepath.Join(d, "x"), "/pas\n la"}
	etats := Prendre(chemins)
	doit(t, Ecrire(ref, chemins, etats))
	lue, err := Lire(ref)
	if err != nil || strings.Join(lue.Chemins, "|") != strings.Join(chemins, "|") || len(lue.Etats) != 2 || len(Comparer(lue.Etats, etats)) != 0 {
		t.Fatalf("relecture : %+v, %v", lue, err)
	}
	if texte, _ := os.ReadFile(ref); lue.SHA256 != sha(string(texte)) {
		t.Errorf("empreinte de la référence : %s", lue.SHA256)
	}
	if info, _ := os.Stat(ref); info.Mode().Perm() != 0o600 {
		t.Errorf("droits de la référence : %v", info.Mode())
	}
	if err := Ecrire(ref, chemins, etats); !os.IsExist(err) {
		t.Errorf("référence écrasée : %v", err)
	}
	for nom, contenu := range map[string]string{
		"vide": "", "coupee": `{"format":1,"chemins":["/a"],"etats":{"/a`, "autre format": `{"format":2,"chemins":["/a"],"etats":{}}`,
		"sans chemins": `{"format":1,"etats":{}}`, "sans etats": `{"format":1,"chemins":["/a"]}`,
		"relatif": `{"format":1,"chemins":["a"],"etats":{}}`, "champ inconnu": `{"format":1,"chemins":["/a"],"etats":{},"x":1}`,
	} {
		if _, err := Lire(ecrire(t, filepath.Join(d, "abimee"), contenu)); err == nil {
			t.Errorf("référence %s acceptée", nom)
		}
	}
	doit(t, os.Chmod(ref, 0o620))
	if _, err := Lire(ref); err == nil {
		t.Error("référence modifiable par le groupe acceptée")
	}
}

// TestLireListe : commentaires sautés, chemins nettoyés, et refus de ce qui surveillerait autre chose que prévu.
func TestLireListe(t *testing.T) {
	d := t.TempDir()
	chemins, err := LireListe(ecrire(t, filepath.Join(d, "l"), "# note\n\n /etc/ssh/ \r\n/a/../b\n"))
	if err != nil || strings.Join(chemins, "|") != "/etc/ssh|/b" {
		t.Errorf("%q, %v", chemins, err)
	}
	for _, mauvais := range []string{"", "# rien\n", "relatif\n", "~/.ssh\n", "/\n", "/etc/..\n"} {
		if c, err := LireListe(ecrire(t, filepath.Join(d, "l"), mauvais)); err == nil {
			t.Errorf("liste %q acceptée : %q", mauvais, c)
		}
	}
}

// TestEchange : la course de TestCourse, mais figée au pire moment : entre « vu » et « ouvert », un autre fichier (ou
// dossier) du MÊME dossier a pris la place. os.Root l'accepte, puisqu'on ne sort pas ; c'est à nous de le voir.
func TestEchange(t *testing.T) {
	d := t.TempDir()
	racine, err := os.OpenRoot(d)
	doit(t, err)
	defer racine.Close()

	// Même taille et même date de changement : seul l'inode distingue les deux fichiers. La date est recopiée à la main,
	// parce que le noyau en donne presque toujours deux différentes.
	ecrire(t, filepath.Join(d, "a"), "123")
	ecrire(t, filepath.Join(d, "b"), "456")
	vuA, err := racine.Lstat("a")
	doit(t, err)
	vuB, err := racine.Lstat("b")
	doit(t, err)
	vuA.Sys().(*syscall.Stat_t).Ctim = vuB.Sys().(*syscall.Stat_t).Ctim
	if h, err := (&visite{reste: 100}).empreinte(racine, "b", vuA); h != "" || raison(err) != errChange.Error() {
		t.Errorf("fichier échangé : %q, %v", h, err)
	}

	ecrire(t, filepath.Join(d, "vrai", "x"), "")
	ecrire(t, filepath.Join(d, "autre", "y"), "")
	doit(t, os.Symlink("autre", filepath.Join(d, "lien")))
	vu, err := racine.Lstat("vrai")
	doit(t, err)
	v := visite{etats: map[string]Etat{}, reste: 100}
	if err := v.descendre(racine, "lien", "/lien", vu); err == nil || len(v.etats) != 0 {
		t.Errorf("dossier échangé : %v, %v", err, v.etats)
	}
}

// TestTubeALaPlaceDUnDossier : un tube ne doit pas bloquer gardien, ni comme parent d'un chemin de la liste, ni au
// moment de descendre. Le délai fait échouer le test au lieu de le laisser attendre.
func TestTubeALaPlaceDUnDossier(t *testing.T) {
	d := t.TempDir()
	doit(t, syscall.Mkfifo(filepath.Join(d, "tube"), 0o600))
	ecrire(t, filepath.Join(d, "vrai", "x"), "")
	fini := make(chan struct{})
	go func() {
		defer close(fini)
		if e := Prendre([]string{filepath.Join(d, "tube", "cle")})[d+"/tube/cle"]; e.Erreur != "not a directory" {
			t.Errorf("parent : %+v", e)
		}
		racine, _ := os.OpenRoot(d)
		defer racine.Close()
		vu, _ := racine.Lstat("vrai")
		v := visite{etats: map[string]Etat{}, reste: 100}
		if err := v.descendre(racine, "tube", "/tube", vu); err == nil {
			t.Error("tube pris pour un dossier")
		}
	}()
	select {
	case <-fini:
	case <-time.After(5 * time.Second):
		t.Fatal("gardien est bloqué devant le tube")
	}
}

// TestLimites : trop de données au total, ou un chemin trop long, sont signalés ; le chemin suivant de la liste a son
// propre total.
func TestLimites(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, n := range []string{"1", "2", "3"} {
		ecrire(t, filepath.Join(a, n), "1234")
	}
	ecrire(t, filepath.Join(b, "1"), "1234")
	ancien := maxTotal
	maxTotal = 9
	t.Cleanup(func() { maxTotal = ancien })
	etats, refuses := Prendre([]string{a, b}), 0
	for _, e := range etats {
		if e.Erreur == errTotal.Error() {
			refuses++
		}
	}
	if refuses != 1 || etats[b+"/1"].SHA256 != sha("1234") {
		t.Errorf("%d refus, attendu 1 : %v", refuses, etats)
	}

	// Un chemin de plus de 4096 octets se crée dossier par dossier.
	racine, err := os.OpenRoot(b)
	doit(t, err)
	for range 20 {
		nom := strings.Repeat("n", 250)
		doit(t, racine.Mkdir(nom, 0o700))
		suivant, err := racine.OpenRoot(nom)
		doit(t, err)
		racine.Close()
		racine = suivant
	}
	racine.Close()
	long := false
	for chemin, e := range Prendre([]string{b}) {
		long = long || e.Erreur == errLong.Error()
		if len(chemin) > maxChemin {
			t.Errorf("chemin de %d octets gardé", len(chemin))
		}
	}
	if !long {
		t.Error("chemin trop long pas signalé")
	}
}

// TestDeConfiance : la référence doit m'appartenir, ou appartenir à root. (Les tests ne peuvent pas changer le
// propriétaire d'un fichier : go.sh leur retire ce droit.)
func TestDeConfiance(t *testing.T) {
	if moi := uint32(os.Geteuid()); !deConfiance(moi) || !deConfiance(0) || deConfiance(moi+1) {
		t.Error("mauvais comptes acceptés ou refusés")
	}
}

// TestDossierInonde : un dossier rempli exprès est signalé, et ne prive pas le chemin suivant de la liste. Ses états
// recopiés quand il se ferme sont bornés aussi.
func TestDossierInonde(t *testing.T) {
	ancien := maxEntrees
	maxEntrees = 5
	t.Cleanup(func() { maxEntrees = ancien })
	a, b := t.TempDir(), t.TempDir()
	for _, n := range strings.Split("1 2 3 4 5 6 7 8", " ") {
		ecrire(t, filepath.Join(a, n), "")
	}
	ecrire(t, filepath.Join(b, "cle"), "abc")
	etats := Prendre([]string{a, b})
	if etats[a].Erreur != errTrop.Error() || etats[b+"/cle"].SHA256 != sha("abc") || etats[b].Erreur != "" {
		t.Errorf("inondé %+v, suivant %+v", etats[a], etats[b+"/cle"])
	}
	avant := map[string]Etat{"/d": {Type: Dossier}}
	for _, n := range strings.Split("1 2 3 4 5 6 7 8", " ") {
		avant["/d/"+n] = Etat{Type: Fichier}
	}
	apres := map[string]Etat{"/d": {Type: Dossier, Erreur: "non"}}
	// 9 états connus : le dossier, 4 recopiés, et 4 « perdus de vue » qui doivent se voir.
	c := Comparer(avant, apres)
	perdus := 0
	for _, x := range c {
		if x.Action == Illisible && x.Apres.Erreur == "perdu de vue" {
			perdus++
		}
	}
	if len(c) != 5 || perdus != 4 || len(apres) != 5 {
		t.Errorf("%d changements dont %d perdus de vue, %d états gardés", len(c), perdus, len(apres))
	}
}
