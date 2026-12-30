// Tests du journal : son format, sa taille, et sa place.
package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/PiotrGc/gardien/internal/photo"
)

// lignes relit un journal : chaque ligne doit être un objet JSON.
func lignes(t *testing.T, chemin string) []map[string]any {
	t.Helper()
	texte, err := os.ReadFile(chemin)
	if err != nil {
		t.Fatal(err)
	}
	var liste []map[string]any
	for l := range strings.Lines(string(texte)) {
		var champs map[string]any
		if err := json.Unmarshal([]byte(l), &champs); err != nil {
			t.Fatalf("ligne %q : %v", l, err)
		}
		liste = append(liste, champs)
	}
	return liste
}

// TestJournal : de bout en bout. Une ligne par changement, même avec un nom fait pour en créer une fausse, et ni
// contenu ni empreinte.
func TestJournal(t *testing.T) {
	d, liste, ref := preparer(t)
	j := filepath.Join(filepath.Dir(d), "j.log")
	essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref)
	os.Chmod(filepath.Join(d, "cle"), 0o644)
	os.WriteFile(filepath.Join(d, "cle"), []byte("AUTRE-SECRET"), 0o644)
	os.WriteFile(filepath.Join(d, "x\n{\"action\":\"rien\"}"), nil, 0o600)
	essayer(t, aRegarder, "-comparer", ref, "-journal", j)

	l := lignes(t, j)
	if len(l) != 2 {
		t.Fatalf("%d lignes, attendu 2 : %v", len(l), l)
	}
	champs, _ := json.Marshal(l[0]["champs"])
	if l[0]["action"] != "modifie" || l[0]["chemin"] != d+"/cle" || string(champs) != `["contenu","droits","taille"]` || l[0]["droits_avant"] != "0600" || l[0]["droits"] != "0644" {
		t.Errorf("modification : %v", l[0])
	}
	if l[1]["action"] != "ajoute" || !strings.HasPrefix(l[1]["chemin"].(string), d+`/x\n{`) {
		t.Errorf("ajout : %v", l[1])
	}
	texte, _ := os.ReadFile(j)
	if strings.Contains(string(texte), "SECRET") || strings.Contains(string(texte), "sha") {
		t.Errorf("le journal en dit trop : %s", texte)
	}
	if info, _ := os.Stat(j); info.Mode().Perm() != 0o600 {
		t.Errorf("droits du journal : %v", info.Mode())
	}
}

// TestLigneSuppression : une suppression dit ce qu'était le fichier ; un chemin géant tient dans une ligne de 64 Kio.
func TestLigneSuppression(t *testing.T) {
	chemin := filepath.Join(t.TempDir(), "j")
	j, err := ouvrirJournal(chemin, maxJournal)
	if err != nil {
		t.Fatal(err)
	}
	geant := strings.Repeat("<", 100_000) // « < » devient \u003c : le pire cas
	for _, c := range []photo.Changement{
		{Chemin: "/a", Action: photo.Supprime, Avant: photo.Etat{Type: photo.Fichier, Droits: "0600"}},
		{Chemin: geant, Action: photo.Ajoute, Apres: photo.Etat{Type: photo.Lien, Cible: geant}},
	} {
		if err := j.ecrire(c); err != nil {
			t.Fatal(err)
		}
	}
	if l := lignes(t, chemin); l[0]["type"] != "fichier" || l[0]["droits"] != "0600" || !strings.HasSuffix(l[1]["chemin"].(string), "<…") {
		t.Errorf("lignes : %.300v", l)
	}
	if j.taille > 64<<10 {
		t.Errorf("%d octets : Sonde jetterait la ligne", j.taille)
	}
}

// TestRotation : jamais plus de deux fichiers de la taille maximale, sans perdre la dernière ligne, même après une reprise.
func TestRotation(t *testing.T) {
	chemin := filepath.Join(t.TempDir(), "j")
	for range 20 { // rouvert à chaque fois : la taille déjà écrite doit compter
		j, err := ouvrirJournal(chemin, 300)
		if err != nil {
			t.Fatal(err)
		}
		if err := j.ecrire(photo.Changement{Chemin: "/a", Action: photo.Ajoute}); err != nil {
			t.Fatal(err)
		}
		j.f.Close()
	}
	for _, c := range []string{chemin, chemin + ".1"} {
		if info, err := os.Stat(c); err != nil || info.Size() > 300 || info.Size() == 0 {
			t.Errorf("%s : %v, %v", c, info, err)
		}
	}
}

// TestPlaceDuJournal : refusé dans un dossier surveillé, même par un lien ; accepté dans un dossier au nom voisin.
func TestPlaceDuJournal(t *testing.T) {
	d, liste, ref := preparer(t)
	essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref)
	raccourci := filepath.Join(filepath.Dir(d), "raccourci")
	os.Symlink(d, raccourci)
	os.Mkdir(d+"-voisin", 0o700)
	essayer(t, enErreur, "-comparer", ref, "-journal", filepath.Join(d, "j.log"))
	essayer(t, enErreur, "-comparer", ref, "-journal", filepath.Join(raccourci, "j.log"))
	essayer(t, enErreur, "-comparer", ref, "-journal", filepath.Join(d, "..", "nulle", "part"))
	essayer(t, rienDeNeuf, "-comparer", ref, "-journal", d+"-voisin/j.log")
	if _, err := os.Stat(filepath.Join(d, "j.log")); err == nil {
		t.Error("journal créé dans le dossier surveillé")
	}
	// Un lien, un périphérique ou un fichier ouvert aux autres à la place du journal : refusés, et rien n'y est écrit.
	victime, lien := filepath.Join(d, "..", "victime"), filepath.Join(d, "..", "lien.log")
	os.WriteFile(victime, nil, 0o600)
	os.Symlink(victime, lien)
	essayer(t, enErreur, "-comparer", ref, "-journal", lien)
	essayer(t, enErreur, "-comparer", ref, "-journal", "/dev/full")
	tube := filepath.Join(d, "..", "tube.log")
	syscall.Mkfifo(tube, 0o600)
	lecteur, err := os.OpenFile(tube, os.O_RDWR, 0) // sans lecteur, l'ouverture échouerait pour une autre raison
	if err != nil {
		t.Fatal(err)
	}
	defer lecteur.Close()
	essayer(t, enErreur, "-comparer", ref, "-journal", tube)
	os.Chmod(victime, 0o644)
	essayer(t, enErreur, "-comparer", ref, "-journal", victime)
}

// TestPanneDuJournal : une ligne impossible à écrire est une erreur, une fois ou en continu, et tout reste affiché.
// Un fichier déjà fermé joue le disque plein.
func TestPanneDuJournal(t *testing.T) {
	j, err := ouvrirJournal(filepath.Join(t.TempDir(), "j"), maxJournal)
	if err != nil {
		t.Fatal(err)
	}
	j.f.Close()
	sortie := &tampon{}
	r := &rapport{sortie, j}
	if err := r.ecrire([]photo.Changement{{Chemin: "/a", Action: photo.Ajoute}, {Chemin: "/b", Action: photo.Ajoute}}); err == nil || !strings.Contains(sortie.String(), "/b") {
		t.Errorf("une fois : %v, affiché %q", err, sortie)
	}
	// Et l'inverse : une sortie fermée est une erreur aussi, mais le journal reçoit tout.
	chemin := filepath.Join(t.TempDir(), "j")
	bon, err := ouvrirJournal(chemin, maxJournal)
	if err != nil {
		t.Fatal(err)
	}
	defer bon.f.Close()
	if err := (&rapport{j.f, bon}).ecrire([]photo.Changement{{Chemin: "/a", Action: photo.Ajoute}}); err == nil || len(lignes(t, chemin)) != 1 {
		t.Errorf("sortie fermée : %v, %d lignes au journal", err, len(lignes(t, chemin)))
	}
	d := t.TempDir() // absent de la référence : un ajout à signaler tout de suite
	if err := suivre(t.Context(), []string{d}, map[string]photo.Etat{}, time.Hour, r, &tampon{}); err == nil {
		t.Error("en continu : panne tue")
	}
	// La même chose sans journal, donc sans signe de vie : c'est bien le changement perdu qui arrête gardien, et pas le
	// signe, qui échoue juste après sur le même fichier et cacherait l'oubli.
	court, annuler := context.WithTimeout(t.Context(), 3*time.Second)
	defer annuler()
	if err := suivre(court, []string{d}, map[string]photo.Etat{}, time.Hour, &rapport{j.f, nil}, &tampon{}); err == nil {
		t.Error("en continu, sortie fermée : panne tue")
	}
}
