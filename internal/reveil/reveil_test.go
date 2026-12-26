// Tests du réveil, avec le vrai inotify, sur des dossiers temporaires.
package reveil

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// reveille dit si un signal arrive dans le délai.
func reveille(r *Reveil, delai time.Duration) bool {
	select {
	case <-r.Signal:
		return true
	case <-time.After(delai):
		return false
	}
}

// TestReveil : chaque sorte de changement réveille ; lire, ou un autre nom que celui demandé, non.
func TestReveil(t *testing.T) {
	r, err := Nouveau()
	if err != nil {
		t.Fatal(err)
	}
	d, parent := t.TempDir(), t.TempDir()
	f := filepath.Join(d, "f")
	os.WriteFile(f, []byte("a"), 0o600)
	for _, attendu := range []bool{true, false} { // la seconde fois, le dossier est déjà surveillé
		if neuf, err := r.Dossier(d); err != nil || neuf != attendu {
			t.Fatalf("Dossier : %v, %v", neuf, err)
		}
		for _, nom := range []string{"voulu", "aussi"} {
			if neuf, err := r.Nom(parent, nom); err != nil || neuf != attendu {
				t.Fatalf("Nom : %v, %v", neuf, err)
			}
		}
	}
	for _, c := range []struct {
		nom     string
		faire   func() error
		attendu bool
	}{
		{"lire", func() error { _, err := os.ReadFile(f); return err }, false},
		{"écrire", func() error { return os.WriteFile(f, []byte("b"), 0o600) }, true},
		{"droits", func() error { return os.Chmod(f, 0o644) }, true},
		{"créer", func() error { return os.Mkdir(filepath.Join(d, "x"), 0o700) }, true},
		{"renommer", func() error { return os.Rename(f, f+"2") }, true},
		{"supprimer", func() error { return os.Remove(f + "2") }, true},
		{"autre nom du parent", func() error { return os.WriteFile(filepath.Join(parent, "autre"), nil, 0o600) }, false},
		{"premier nom voulu", func() error { return os.WriteFile(filepath.Join(parent, "voulu"), nil, 0o600) }, true},
		{"second nom voulu", func() error { return os.WriteFile(filepath.Join(parent, "aussi"), nil, 0o600) }, true},
		{"dossier supprimé", func() error { return os.RemoveAll(d) }, true},
	} {
		if err := c.faire(); err != nil {
			t.Fatal(err)
		}
		if obtenu := reveille(r, 200*time.Millisecond); obtenu != c.attendu {
			t.Errorf("%s : réveillé = %v, attendu %v", c.nom, obtenu, c.attendu)
		}
		for reveille(r, 50*time.Millisecond) { // les événements suivants du même geste
		}
	}
	os.Mkdir(d, 0o700)
	if neuf, err := r.Dossier(d); err != nil || !neuf {
		t.Errorf("dossier recréé : %v, %v", neuf, err)
	}
	os.Symlink(d, filepath.Join(parent, "lien"))
	if _, err := r.Dossier(filepath.Join(parent, "lien")); err == nil {
		t.Error("lien suivi")
	}
	r.Fermer()
	select {
	case <-r.Panne:
	case <-time.After(time.Second):
		t.Error("la fermeture n'arrête pas l'écoute")
	}
}

// TestDebordement : la file pleine du noyau (wd = -1) réveille, même si aucun dossier ne correspond.
func TestDebordement(t *testing.T) {
	r := &Reveil{noms: map[int32]map[string]bool{}}
	evenement := make([]byte, tailleEntete)
	for i := range 4 {
		evenement[i] = 0xff // wd = -1
	}
	evenement[5] = 0x40 // IN_Q_OVERFLOW = 0x4000 (petit-boutiste, comme tous mes PC)
	if !r.compte(evenement) {
		t.Error("événements perdus sans réveil")
	}
	if r.compte(make([]byte, tailleEntete)) {
		t.Error("réveillé par un dossier inconnu")
	}
}
