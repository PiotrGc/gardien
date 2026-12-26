// Tests de la ligne de commande, de bout en bout, sur un dossier temporaire.
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// essayer lance Gardien avec ces arguments et vérifie son code de sortie.
func essayer(t *testing.T, code int, args ...string) (sortie, erreurs string) {
	t.Helper()
	var s, e bytes.Buffer
	if obtenu := lancer(t.Context(), args, &s, &e); obtenu != code {
		t.Fatalf("gardien %q : code %d, attendu %d\n%s%s", args, obtenu, code, &s, &e)
	}
	return s.String(), e.String()
}

// preparer crée un dossier surveillé (un fichier « cle ») et sa liste, et rend leurs chemins et celui de la référence.
func preparer(t *testing.T) (dossier, liste, reference string) {
	t.Helper()
	d := t.TempDir()
	dossier, liste, reference = filepath.Join(d, "surveille"), filepath.Join(d, "liste"), filepath.Join(d, "ref.json")
	for _, err := range []error{
		os.Mkdir(dossier, 0o700),
		os.WriteFile(filepath.Join(dossier, "cle"), []byte("CONTENU-SECRET"), 0o600),
		os.WriteFile(liste, []byte(dossier+"\n"+filepath.Join(d, "pas-encore")+"\n"), 0o600),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return dossier, liste, reference
}

// TestPhotoPuisComparer : rien de neuf, puis un changement, une suppression, et un chemin absent qui apparaît.
func TestPhotoPuisComparer(t *testing.T) {
	d, liste, ref := preparer(t)
	sortie, erreurs := essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref)
	if !strings.HasPrefix(sortie, "2 fichiers") || !strings.Contains(erreurs, "pas-encore (signalé s'il apparaît)") {
		t.Errorf("photo : %q %q", sortie, erreurs)
	}
	if sortie, _ := essayer(t, rienDeNeuf, "-comparer", ref); sortie != "" {
		t.Errorf("rien n'a changé, mais : %q", sortie)
	}
	os.WriteFile(filepath.Join(d, "cle"), []byte("CONTENU-CHANGE"), 0o600)
	os.WriteFile(filepath.Join(d, "..", "pas-encore"), nil, 0o600)
	sortie, _ = essayer(t, aRegarder, "-comparer", ref)
	if !strings.Contains(sortie, "modifie   "+d+"/cle (contenu)\n") || !strings.Contains(sortie, "ajoute    ") || strings.Count(sortie, "\n") != 2 {
		t.Errorf("comparaison : %q", sortie)
	}
	essayer(t, enErreur, "-liste", liste, "-photo", ref) // jamais écrasée
}

// TestPhotoIllisible : la photo est prise, mais le code et le message disent qu'elle est incomplète.
func TestPhotoIllisible(t *testing.T) {
	d, liste, ref := preparer(t)
	os.Chmod(filepath.Join(d, "cle"), 0)
	if _, erreurs := essayer(t, aRegarder, "-liste", liste, "-photo", ref); !strings.Contains(erreurs, "illisible "+d+"/cle (permission denied)") {
		t.Errorf("message : %q", erreurs)
	}
}

// TestMauvaisesOptions : une demande bancale est refusée, jamais devinée.
func TestMauvaisesOptions(t *testing.T) {
	_, liste, ref := preparer(t)
	for _, args := range [][]string{{}, {"-photo", ref}, {"-liste", liste}, {"-comparer", ref}, {"-liste", liste, "-photo", ref, "-comparer", ref}, {"-liste", liste, "-photo", ref, "enplus"}, {"-inconnue"},
		{"-liste", liste, "-photo", ref, "-suivre"}, {"-comparer", ref, "-suivre", "-periode", "0s"}} {
		essayer(t, enErreur, args...)
	}
	if _, err := os.Stat(ref); err == nil {
		t.Error("une référence a été créée malgré tout")
	}
}
