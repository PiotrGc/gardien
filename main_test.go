// Tests de la ligne de commande, de bout en bout, sur un dossier temporaire.
package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain : relancé avec GARDIEN_MAIN=1, le programme de test devient gardien. C'est la façon d'essayer main() pour de
// vrai (signaux, sortie standard) sans construire un binaire à part.
func TestMain(m *testing.M) {
	if os.Getenv("GARDIEN_MAIN") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// TestSortieCoupee : la sortie est un tube que plus personne ne lit. Le journal reçoit quand même tout, et le code de
// sortie est celui d'une erreur.
func TestSortieCoupee(t *testing.T) {
	d, liste, ref := preparer(t)
	j := filepath.Join(filepath.Dir(d), "j.log")
	essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref)
	for _, n := range []string{"a", "b", "c"} {
		os.WriteFile(filepath.Join(d, n), nil, 0o600)
	}
	lecture, ecriture, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	lecture.Close()
	defer ecriture.Close()
	// Semgrep se méfie de toute commande variable ; ici, le programme de test se relance lui-même, sur ses fichiers.
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	c := exec.Command(os.Args[0], "-comparer", ref, "-journal", j)
	c.Env = append(os.Environ(), "GARDIEN_MAIN=1")
	c.Stdout = ecriture
	c.Run() // l'erreur est attendue : c'est le code de sortie qui compte
	if code := c.ProcessState.ExitCode(); code != enErreur {
		t.Errorf("code %d (-1 : tué par un signal), attendu %d", code, enErreur)
	}
	if n := len(lignes(t, j)); n != 3 {
		t.Errorf("%d lignes au journal, attendu 3", n)
	}
}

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

// TestComparerDeux : ce qui change d'une référence à l'autre, dont un chemin retiré de la liste, sans lire le disque.
func TestComparerDeux(t *testing.T) {
	d, liste, ref := preparer(t)
	essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref)
	if sortie, _ := essayer(t, rienDeNeuf, "-comparer", ref, "-avec", ref); sortie != "" {
		t.Errorf("la même, mais : %q", sortie)
	}
	os.WriteFile(filepath.Join(d, "cle"), []byte("CONTENU-CHANGE"), 0o600)
	os.WriteFile(liste, []byte(d+"\n/nouveau\n"), 0o600)
	essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref+"2")
	os.Remove(filepath.Join(d, "cle")) // le disque ne compte pas
	sortie, _ := essayer(t, aRegarder, "-comparer", ref, "-avec", ref+"2")
	if attendu := "plus surveillé : " + filepath.Join(d, "..", "pas-encore") + "\nsurveillé en plus : /nouveau\nmodifie   " + d + "/cle (contenu)\n"; sortie != attendu {
		t.Errorf("obtenu :\n%sattendu :\n%s", sortie, attendu)
	}
	essayer(t, enErreur, "-comparer", ref, "-avec", liste)
	// Une seule sorte de différence à la fois : chacune suffit à changer le code de sortie.
	essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref+"3")
	essayer(t, aRegarder, "-comparer", ref+"2", "-avec", ref+"3") // même liste, « cle » supprimée
	os.WriteFile(liste, []byte(d+"\n/autre\n"), 0o600)
	essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref+"4")
	essayer(t, aRegarder, "-comparer", ref+"3", "-avec", ref+"4") // mêmes fichiers, autre liste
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
		{"-liste", liste, "-photo", ref, "-avec", ref}, {"-comparer", ref, "-avec", ref, "-suivre"}, {"-liste", liste, "-photo", ref, "-suivre"}, {"-comparer", ref, "-suivre", "-periode", "0s"},
		{"-liste", liste, "-photo", ref, "-attendue", strings.Repeat("0", 64)}, {"-attendue", strings.Repeat("0", 64)}} {
		essayer(t, enErreur, args...)
	}
	if _, err := os.Stat(ref); err == nil {
		t.Error("une référence a été créée malgré tout")
	}
}

// TestEmpreinteAttendue : la bonne empreinte laisse comparer. Une référence refaite par quelqu'un d'autre est refusée, une
// fois comme en continu, avant de dire quoi que ce soit sur les fichiers.
func TestEmpreinteAttendue(t *testing.T) {
	d, liste, ref := preparer(t)
	essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref)
	texte, err := os.ReadFile(ref)
	if err != nil {
		t.Fatal(err)
	}
	bonne := fmt.Sprintf("%x", sha256.Sum256(texte))
	essayer(t, rienDeNeuf, "-comparer", ref, "-attendue", bonne)
	essayer(t, rienDeNeuf, "-comparer", ref, "-attendue", strings.ToUpper(bonne))
	// Vide ou mal recopiée : refusée, et dite comme telle. Ce n'est pas la preuve que quelqu'un a refait la référence.
	for _, mauvaise := range []string{"", " ", "bonjour", bonne[:63], bonne + "0", bonne + "\n", "g" + bonne[1:]} {
		sortie, erreurs := essayer(t, enErreur, "-comparer", ref, "-attendue", mauvaise)
		if sortie != "" || !strings.Contains(erreurs, "n'est pas une empreinte") || strings.Contains(erreurs, "quelqu'un d'autre") {
			t.Errorf("%q : %q %q", mauvaise, sortie, erreurs)
		}
	}

	// L'attaque : changer le fichier, puis refaire la référence. Sans -attendue, plus rien ne se voit.
	os.WriteFile(filepath.Join(d, "cle"), []byte("CONTENU-CHANGE"), 0o600)
	os.Remove(ref)
	essayer(t, rienDeNeuf, "-liste", liste, "-photo", ref)
	essayer(t, rienDeNeuf, "-comparer", ref)
	for _, enPlus := range [][]string{nil, {"-suivre"}} {
		sortie, erreurs := essayer(t, enErreur, append([]string{"-comparer", ref, "-attendue", bonne}, enPlus...)...)
		if sortie != "" || !strings.Contains(erreurs, "n'est PAS celle attendue") || !strings.Contains(erreurs, bonne) {
			t.Errorf("%v : %q %q", enPlus, sortie, erreurs)
		}
	}
	essayer(t, enErreur, "-comparer", ref, "-avec", ref, "-attendue", bonne)
}
