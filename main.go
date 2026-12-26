// Gardien : dire quand un fichier sensible change. Il prend une photo de référence d'une liste de chemins
// (empreinte, droits, propriétaire, taille), puis compare l'état actuel à cette photo.
// Il ne fait que lire ce qu'il surveille, et n'affiche jamais le contenu d'un fichier.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/PiotrGc/gardien/internal/photo"
)

// version est affichée par « gardien -version ». Elle suit les versions du plan (V0.1 → 0.1.0).
const version = "0.1.0"

// Les codes de sortie, comme ceux de diff : un script sait s'il faut s'inquiéter sans lire le texte.
const (
	rienDeNeuf = 0
	aRegarder  = 1 // un changement, ou un fichier illisible
	enErreur   = 2
)

func main() {
	os.Exit(lancer(os.Args[1:], os.Stdout, os.Stderr))
}

// lancer fait tout le travail de main et rend le code de sortie : les tests l'appellent sans lancer de programme.
func lancer(args []string, sortie, erreurs io.Writer) int {
	options := flag.NewFlagSet("gardien", flag.ContinueOnError)
	options.SetOutput(erreurs)
	afficherVersion := options.Bool("version", false, "affiche la version et quitte")
	liste := options.String("liste", "", "avec -photo : le fichier des chemins à surveiller (un par ligne, absolus)")
	prendre := options.String("photo", "", "crée cette référence à partir de -liste (refuse d'en écraser une)")
	comparer := options.String("comparer", "", "compare l'état actuel à cette référence")
	cheminJournal := options.String("journal", "", "avec -comparer : ajoute aussi chaque changement à ce journal (JSON, pour Sonde)")
	if err := options.Parse(args); err != nil {
		return enErreur
	}

	var code int
	var err error
	switch {
	case *afficherVersion:
		fmt.Fprintln(sortie, "gardien", version)
	case options.NArg() > 0:
		err = fmt.Errorf("argument en trop : %q", options.Arg(0))
	case *prendre != "" && *comparer == "" && *liste != "" && *cheminJournal == "":
		code, err = photographier(*liste, *prendre, sortie, erreurs)
	case *comparer != "" && *prendre == "" && *liste == "":
		code, err = verifier(*comparer, *cheminJournal, sortie)
	default:
		err = errors.New("choisir -liste chemins.txt -photo reference.json, ou -comparer reference.json")
	}
	if err != nil {
		fmt.Fprintln(erreurs, "gardien :", err)
		return enErreur
	}
	return code
}

// photographier crée la référence, et dit ce qu'elle ne couvre pas : fichiers illisibles et chemins absents.
func photographier(liste, reference string, sortie, erreurs io.Writer) (int, error) {
	chemins, err := photo.LireListe(liste)
	if err != nil {
		return 0, fmt.Errorf("liste : %w", err)
	}
	etats := photo.Prendre(chemins)
	if err := photo.Ecrire(reference, chemins, etats); err != nil {
		return 0, fmt.Errorf("référence : %w", err)
	}
	code := rienDeNeuf
	for _, c := range photo.Comparer(etats, etats) { // comparée à elle-même : il ne reste que les illisibles
		fmt.Fprintln(erreurs, c)
		code = aRegarder
	}
	for _, c := range chemins {
		if _, present := etats[photo.Lisible(c)]; !present {
			fmt.Fprintln(erreurs, "absent   ", photo.Lisible(c), "(signalé s'il apparaît)")
		}
	}
	fmt.Fprintf(sortie, "%d fichiers et dossiers dans la référence\n", len(etats))
	return code, nil
}

// verifier affiche ce qui a changé depuis la référence, une ligne par changement, et l'écrit dans le journal s'il y en
// a un. Le journal est ouvert avant de chercher : un journal impossible à écrire se voit même quand rien n'a changé.
func verifier(reference, cheminJournal string, sortie io.Writer) (int, error) {
	chemins, avant, err := photo.Lire(reference)
	if err != nil {
		return 0, err
	}
	var j *journal
	if cheminJournal != "" {
		if err := horsSurveillance(cheminJournal, chemins); err != nil {
			return 0, fmt.Errorf("journal : %w", err)
		}
		if j, err = ouvrirJournal(cheminJournal, maxJournal); err != nil {
			return 0, fmt.Errorf("journal : %w", err)
		}
		defer func() { j.f.Close() }()
	}
	changements := photo.Comparer(avant, photo.Prendre(chemins))
	for _, c := range changements {
		fmt.Fprintln(sortie, c)
	}
	// Tout est affiché avant d'écrire : un disque plein ne cache pas la fin de la liste.
	for _, c := range changements {
		if j == nil {
			break
		}
		if err := j.ecrire(c); err != nil {
			return 0, fmt.Errorf("journal : %w", err)
		}
	}
	if len(changements) > 0 {
		return aRegarder, nil
	}
	return rienDeNeuf, nil
}
