// Tests de la surveillance en continu, de bout en bout, avec le vrai inotify, sur des dossiers temporaires.
package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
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

	// Chaque changement une seule fois, y compris le fichier illisible depuis le début ; et autant dans le journal.
	vues := map[string]int{}
	for l := range strings.Lines(sortie.String()) {
		if vues[l]++; vues[l] > 1 {
			t.Errorf("répété : %q", l)
		}
	}
	if vues["illisible "+d+"/ferme (permission denied)\n"] != 1 {
		t.Errorf("fichier illisible : %s", sortie)
	}
	if n := len(lignes(t, j)); n != strings.Count(sortie.String(), "\n") {
		t.Errorf("%d lignes au journal, affiché :\n%s", n, sortie)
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
