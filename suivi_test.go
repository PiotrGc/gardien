// Tests de la surveillance en continu, de bout en bout, avec le vrai inotify, sur des dossiers temporaires.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PiotrGc/gardien/internal/photo"
)

// tampon garde ce que gardien affiche. Un verrou : le test lit pendant que gardien écrit.
type tampon struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (t *tampon) Write(p []byte) (int, error) { t.mu.Lock(); defer t.mu.Unlock(); return t.b.Write(p) }
func (t *tampon) String() string              { t.mu.Lock(); defer t.mu.Unlock(); return t.b.String() }

// attendre patiente jusqu'à voir ce texte.
func (t *tampon) attendre(test *testing.T, texte string) {
	test.Helper()
	for debut := time.Now(); time.Since(debut) < 8*time.Second; time.Sleep(20 * time.Millisecond) {
		if strings.Contains(t.String(), texte) {
			return
		}
	}
	test.Fatalf("jamais vu : %q\naffiché :\n%s", texte, t)
}

// demarrer lance « gardien -suivre » et attend qu'il soit prêt. arreter l'arrête et vérifie qu'il finit proprement.
func demarrer(t *testing.T, ref, periode string, enPlus ...string) (sortie, erreurs *tampon, arreter func()) {
	t.Helper()
	ctx, annuler := context.WithCancel(context.Background())
	sortie, erreurs = &tampon{}, &tampon{}
	code := make(chan int, 1)
	go func() {
		code <- lancer(ctx, append([]string{"-comparer", ref, "-suivre", "-periode", periode}, enPlus...), sortie, erreurs)
	}()
	t.Cleanup(annuler)
	erreurs.attendre(t, "surveillés")
	return sortie, erreurs, func() {
		t.Helper()
		annuler()
		select {
		case c := <-code:
			if c != rienDeNeuf {
				t.Errorf("code %d à l'arrêt : %s", c, erreurs)
			}
		case <-time.After(5 * time.Second):
			t.Error("gardien ne s'arrête pas")
		}
	}
}

// TestSuivre : la période est d'une heure, donc tout ce qui est vu l'est grâce à inotify.
func TestSuivre(t *testing.T) {
	d, liste, ref := preparer(t)
	j := filepath.Join(filepath.Dir(d), "j.log")
	os.WriteFile(filepath.Join(d, "ferme"), nil, 0)
	essayer(t, aRegarder, "-liste", liste, "-photo", ref)
	os.WriteFile(filepath.Join(d, "avant"), nil, 0o600) // changé pendant que gardien ne tournait pas
	sortie, _, arreter := demarrer(t, ref, "1h", "-journal", j)
	sortie.attendre(t, "ajoute    "+d+"/avant\n")

	os.WriteFile(filepath.Join(d, "cle"), []byte("CONTENU-CHANGE"), 0o600)
	sortie.attendre(t, "modifie   "+d+"/cle (contenu)\n")
	// Un dossier créé et rempli d'un coup : inotify seul ne verrait que le premier niveau.
	os.MkdirAll(filepath.Join(d, "a", "b", "c"), 0o700)
	os.WriteFile(filepath.Join(d, "a", "b", "c", "f"), nil, 0o600)
	sortie.attendre(t, "ajoute    "+d+"/a/b/c/f\n")
	os.WriteFile(filepath.Join(d, "a", "b", "c", "f"), []byte("x"), 0o600) // et il est surveillé ensuite
	sortie.attendre(t, "modifie   "+d+"/a/b/c/f (contenu, taille)\n")
	os.WriteFile(filepath.Join(filepath.Dir(d), "pas-encore"), nil, 0o600)
	sortie.attendre(t, "/pas-encore\n")
	os.RemoveAll(filepath.Join(d, "a"))
	sortie.attendre(t, "supprime  "+d+"/a/b/c/f\n")
	arreter()
	sortie.sansDoublon(t)
	if n := strings.Count(sortie.String(), "illisible "+d+"/ferme (permission denied)\n"); n != 1 {
		t.Errorf("fichier illisible dit %d fois : %s", n, sortie)
	}
	// Une ligne par changement affiché, et un seul signe de vie, celui du démarrage : la période est d'une heure.
	if n, signes := len(lignes(t, j)), signesDeVie(t, j); signes != 1 || n-signes != strings.Count(sortie.String(), "\n") {
		t.Errorf("%d lignes au journal, dont %d signes de vie, affiché :\n%s", n, signes, sortie)
	}
}

// TestReferenceSurveillee : modifier la référence pendant que gardien tourne se voit, et son empreinte est dite au
// démarrage, telle que « sha256sum » la donne.
func TestReferenceSurveillee(t *testing.T) {
	_, liste, ref := preparer(t)
	essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref)
	texte, err := os.ReadFile(ref)
	if err != nil {
		t.Fatal(err)
	}
	sortie, erreurs, arreter := demarrer(t, ref, "1h")
	if attendu := fmt.Sprintf("référence SHA-256 %x\n", sha256.Sum256(texte)); !strings.Contains(erreurs.String(), attendu) {
		t.Errorf("empreinte absente ou fausse : %s", erreurs)
	}
	if sortie.String() != "" {
		t.Errorf("signalé sans raison : %s", sortie)
	}
	os.WriteFile(ref, append(texte, '\n'), 0o600)
	sortie.attendre(t, "modifie   "+ref+" (contenu, taille)\n")
	arreter()
}

// TestIllisibleModifie : un fichier illisible n'est pas répété, mais redit s'il est encore touché : sans empreinte, sa
// date de changement est tout ce qu'on a.
func TestIllisibleModifie(t *testing.T) {
	d, liste, ref := preparer(t)
	ferme := filepath.Join(d, "ferme")
	os.WriteFile(ferme, nil, 0)
	essayer(t, aRegarder, "-liste", liste, "-photo", ref)
	sortie, _, arreter := demarrer(t, ref, "1h")
	ouvert, err := os.OpenFile(filepath.Join(d, "x"), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer ouvert.Close()
	sortie.attendre(t, "ajoute    "+d+"/x\n") // une photo de plus, sans toucher « ferme »
	if n := strings.Count(sortie.String(), "/ferme"); n != 1 {
		t.Fatalf("dit %d fois sans avoir bougé", n)
	}
	os.Chtimes(ferme, time.Now(), time.Now())
	for debut := time.Now(); strings.Count(sortie.String(), "/ferme") < 2; time.Sleep(20 * time.Millisecond) {
		if time.Since(debut) > 8*time.Second {
			t.Fatalf("modification d'un fichier illisible tue :\n%s", sortie)
		}
	}
	arreter()
}

// sansDoublon échoue si une ligne est affichée deux fois.
func (t *tampon) sansDoublon(test *testing.T) {
	test.Helper()
	vues := map[string]bool{}
	for l := range strings.Lines(t.String()) {
		if vues[l] {
			test.Errorf("répété : %q", l)
		}
		vues[l] = true
	}
}

// TestPeriode : ce qu'inotify ne peut pas voir (le dossier parent n'existait pas) est trouvé au contrôle périodique,
// et gardien a prévenu qu'il ne le verrait pas tout de suite.
func TestPeriode(t *testing.T) {
	d, liste, ref := preparer(t)
	loin := filepath.Join(filepath.Dir(d), "pas", "la", "fichier")
	os.WriteFile(liste, []byte(d+"\n"+loin+"\n"), 0o600)
	essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref)
	sortie, erreurs, arreter := demarrer(t, ref, "1s")
	erreurs.attendre(t, "/pas/la : pas de surveillance immédiate")
	time.Sleep(2500 * time.Millisecond) // deux contrôles de plus : le message ne doit pas revenir
	os.MkdirAll(filepath.Dir(loin), 0o700)
	os.WriteFile(loin, nil, 0o600)
	sortie.attendre(t, "ajoute    "+loin+"\n")
	arreter()
	if n := strings.Count(erreurs.String(), "pas de surveillance immédiate"); n != 1 {
		t.Errorf("prévenu %d fois, attendu 1 :\n%s", n, erreurs)
	}
}

// TestRotationEnContinu : le journal tourne pendant que gardien surveille. Rien ne se perd entre les deux fichiers, et la
// suite va dans le neuf. Le journal est ouvert ici, et non par « -journal », pour qu'il tourne à 1 Ko au lieu de 10 Mo.
func TestRotationEnContinu(t *testing.T) {
	d, _, _ := preparer(t)
	chemin := filepath.Join(filepath.Dir(d), "j.log")
	j, err := ouvrirJournal(chemin, 1000)
	if err != nil {
		t.Fatal(err)
	}
	ctx, annuler := context.WithCancel(t.Context())
	defer annuler()
	sortie, erreurs, fini := &tampon{}, &tampon{}, make(chan error, 1)
	go func() {
		fini <- suivre(ctx, []string{d}, photo.Prendre([]string{d}), time.Hour, &rapport{sortie, j}, erreurs)
	}()
	erreurs.attendre(t, "surveillés")
	ajoutes, tourne := 0, false
	for ; ajoutes < 15 && !tourne; ajoutes++ {
		_, err := os.Stat(chemin + ".1")
		tourne = err == nil // et un dernier fichier est créé, après la rotation
		nom := fmt.Sprintf("f%02d", ajoutes)
		os.WriteFile(filepath.Join(d, nom), nil, 0o600)
		sortie.attendre(t, d+"/"+nom+"\n")
	}
	annuler()
	if err := <-fini; err != nil { // le journal n'est plus écrit : il peut être relu
		t.Fatal(err)
	}
	j.f.Close()
	if !tourne {
		t.Fatalf("le journal n'a pas tourné en %d lignes", ajoutes)
	}
	vus := map[any]int{}
	for _, l := range append(lignes(t, chemin+".1"), lignes(t, chemin)...) {
		if l["action"] == "ajoute" {
			vus[l["chemin"]]++
		}
	}
	for i := range ajoutes {
		if c := fmt.Sprintf("%s/f%02d", d, i); vus[c] != 1 {
			t.Errorf("%s : %d fois au journal", c, vus[c])
		}
	}
	for _, c := range []string{chemin, chemin + ".1"} {
		if info, err := os.Stat(c); err != nil || info.Size() == 0 || info.Size() > 1000 {
			t.Errorf("%s : %v, %v", c, info, err)
		}
	}
}

// signesDeVie compte les signes de vie d'un journal, et vérifie qu'ils ne contiennent que l'heure et l'action.
func signesDeVie(t *testing.T, chemin string) (n int) {
	t.Helper()
	for _, l := range lignes(t, chemin) {
		if l["action"] == "en_vie" {
			n++
			if ts, _ := l["ts"].(string); ts == "" || len(l) != 2 {
				t.Errorf("signe de vie : %v", l)
			}
		}
	}
	return n
}

// TestSigneDeVie : un signe à chaque contrôle périodique, même quand rien ne change, et même quand quelqu'un écrit sans
// arrêt dans un dossier surveillé : sinon il suffirait de faire du bruit pour faire taire le signe.
func TestSigneDeVie(t *testing.T) {
	for _, bruit := range []bool{false, true} {
		t.Run(fmt.Sprintf("bruit=%v", bruit), func(t *testing.T) {
			t.Parallel()
			d, liste, ref := preparer(t)
			j := filepath.Join(filepath.Dir(d), "j.log")
			essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref)
			_, _, arreter := demarrer(t, ref, "1s", "-journal", j)
			for debut := time.Now(); signesDeVie(t, j) < 4; time.Sleep(50 * time.Millisecond) {
				if bruit {
					os.WriteFile(filepath.Join(d, "bruit"), []byte(time.Now().String()), 0o600)
				}
				if time.Since(debut) > 20*time.Second {
					t.Fatalf("%d signes de vie en 20 s", signesDeVie(t, j))
				}
			}
			arreter()
		})
	}
}

// TestSigneImpossible : un signe de vie qui ne peut pas être écrit arrête gardien, comme un changement perdu. Sans
// journal, il n'y a pas de signe, et ce n'est pas une erreur.
func TestSigneImpossible(t *testing.T) {
	d := t.TempDir()
	j, err := ouvrirJournal(filepath.Join(t.TempDir(), "j"), maxJournal)
	if err != nil {
		t.Fatal(err)
	}
	j.f.Close() // joue le disque plein
	ctx, annuler := context.WithTimeout(t.Context(), 3*time.Second)
	defer annuler()
	rien := photo.Prendre([]string{d}) // aucun changement : seul le signe est écrit
	if err := suivre(ctx, []string{d}, rien, time.Hour, &rapport{&tampon{}, j}, &tampon{}); err == nil {
		t.Error("signe de vie perdu en silence")
	}
	court, annuler := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer annuler()
	if err := suivre(court, []string{d}, rien, time.Hour, &rapport{&tampon{}, nil}, &tampon{}); err != nil {
		t.Errorf("sans journal : %v", err)
	}
}
