// Gardien : dire quand un fichier sensible change. Il prend une photo de référence d'une liste de chemins
// (empreinte, droits, propriétaire, taille), puis compare l'état actuel à cette photo, une fois ou en continu.
// Il ne fait que lire ce qu'il surveille, et n'affiche jamais le contenu d'un fichier.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/PiotrGc/gardien/internal/photo"
)

// version est affichée par « gardien -version ». Elle suit les versions du plan (V0.1 → 0.1.0).
const version = "0.7.0"

// empreinteValide : une empreinte SHA-256 entière, déjà mise en minuscules.
var empreinteValide = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Les codes de sortie, comme ceux de diff : un script sait s'il faut s'inquiéter sans lire le texte.
const (
	rienDeNeuf = 0
	aRegarder  = 1 // un changement, ou un fichier illisible
	enErreur   = 2
)

func main() {
	// Par défaut, écrire dans un tube fermé (« gardien … | head -1 ») tue un programme Go : le journal n'aurait pas le
	// temps d'être écrit. Ignoré, ce signal devient une erreur ordinaire, que rapport.ecrire sait traiter.
	signal.Ignore(syscall.SIGPIPE)
	// Ctrl+C (SIGINT) ou un arrêt de service (SIGTERM) annulent le contexte : -suivre s'arrête proprement.
	ctx, arreter := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := lancer(ctx, os.Args[1:], os.Stdout, os.Stderr)
	arreter()
	os.Exit(code)
}

// lancer fait tout le travail de main et rend le code de sortie : les tests l'appellent sans lancer de programme.
func lancer(ctx context.Context, args []string, sortie, erreurs io.Writer) int {
	options := flag.NewFlagSet("gardien", flag.ContinueOnError)
	options.SetOutput(erreurs)
	afficherVersion := options.Bool("version", false, "affiche la version et quitte")
	liste := options.String("liste", "", "avec -photo : le fichier des chemins à surveiller (un par ligne, absolus)")
	prendre := options.String("photo", "", "crée cette référence à partir de -liste (refuse d'en écraser une)")
	comparer := options.String("comparer", "", "compare l'état actuel à cette référence")
	avec := options.String("avec", "", "avec -comparer : compare à cette autre référence, sans regarder le disque")
	cheminJournal := options.String("journal", "", "avec -comparer : ajoute aussi chaque changement à ce journal (JSON, pour Sonde), et un signe de vie avec -suivre")
	// nil : pas demandée. Une empreinte demandée mais VIDE (variable oubliée dans un script) doit être refusée : la prendre
	// pour « pas demandée » ferait croire que la référence a été vérifiée.
	var attendue *string
	options.Func("attendue", "avec -comparer : refuse la référence si son empreinte SHA-256 n'est pas celle-ci, notée ailleurs que sur ce PC", func(v string) error {
		v = strings.ToLower(v)
		attendue = &v
		return nil
	})
	suivi := options.Bool("suivre", false, "avec -comparer : continuer à surveiller (Ctrl+C pour arrêter)")
	periode := options.Duration("periode", 5*time.Minute, "avec -suivre : contrôle complet et signe de vie à cet intervalle (1s ou plus)")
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
	case attendue != nil && !empreinteValide.MatchString(*attendue):
		err = fmt.Errorf("-attendue : %q n'est pas une empreinte SHA-256 (64 caractères, de 0 à 9 et de a à f). Rien n'a été vérifié", *attendue)
	case *prendre != "" && *comparer == "" && *liste != "" && *cheminJournal == "" && !*suivi && *avec == "" && attendue == nil:
		code, err = photographier(*liste, *prendre, sortie, erreurs)
	case *comparer != "" && *avec != "" && *prendre == "" && *liste == "" && *cheminJournal == "" && !*suivi && attendue == nil:
		code, err = comparerDeux(*comparer, *avec, sortie)
	case *comparer != "" && *avec == "" && *prendre == "" && *liste == "" && *periode >= time.Second:
		code, err = verifier(ctx, *comparer, attendue, *cheminJournal, *suivi, *periode, sortie, erreurs)
	default:
		err = errors.New("choisir -liste chemins.txt -photo reference.json, ou -comparer reference.json (avec -suivre pour continuer, -periode d'au moins 1s)")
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

// verifier compare l'état actuel à la référence, une fois ou en continu (suivi). Le journal est ouvert avant de
// chercher : un journal impossible à écrire se voit même quand rien n'a changé.
func verifier(ctx context.Context, reference string, attendue *string, cheminJournal string, suivi bool, periode time.Duration, sortie, erreurs io.Writer) (int, error) {
	// La référence est photographiée AVANT d'être lue : en continu, tout changement fait ensuite sera signalé.
	reelle, err := filepath.EvalSymlinks(reference)
	if err != nil {
		return 0, err
	}
	if reelle, err = filepath.Abs(reelle); err != nil {
		return 0, err
	}
	elleMeme := photo.Prendre([]string{reelle})
	lue, err := photo.Lire(reelle)
	if err != nil {
		return 0, err
	}
	// L'empreinte vérifiée est celle des octets qui viennent d'être lus, et rien n'est comparé avant : « rien de neuf » avec
	// une référence truquée serait pire que pas de réponse.
	if attendue != nil && *attendue != lue.SHA256 {
		return 0, fmt.Errorf("la référence n'est PAS celle attendue\n  attendue : %s\n  trouvée  : %s\nSi je ne l'ai pas refaite, quelqu'un d'autre l'a fait", *attendue, lue.SHA256)
	}
	chemins, avant := lue.Chemins, lue.Etats
	r := &rapport{sortie: sortie}
	if cheminJournal != "" {
		if err := horsSurveillance(cheminJournal, chemins); err != nil {
			return 0, fmt.Errorf("journal : %w", err)
		}
		if r.j, err = ouvrirJournal(cheminJournal, maxJournal); err != nil {
			return 0, fmt.Errorf("journal : %w", err)
		}
		defer func() { r.j.f.Close() }()
	}
	if suivi {
		// Celui qui veut cacher un changement modifie la référence, puis relance gardien. La modification se voit, puisque
		// la référence est surveillée elle aussi. Et son empreinte est écrite à chaque démarrage : sous systemd, elle va
		// dans le journal du système, que mon compte peut lire mais pas réécrire. Deux empreintes différentes sans que
		// j'aie refait la référence = quelqu'un d'autre l'a fait.
		chemins = append(chemins, reelle)
		e := elleMeme[photo.Lisible(reelle)]
		e.SHA256 = lue.SHA256 // celle de ce qui a vraiment été lu : un échange entre les deux lignes se verra
		avant[photo.Lisible(reelle)] = e
		fmt.Fprintf(erreurs, "gardien : référence SHA-256 %s\n", lue.SHA256)
		return rienDeNeuf, suivre(ctx, chemins, avant, periode, r, erreurs)
	}
	changements := photo.Comparer(avant, photo.Prendre(chemins))
	if err := r.ecrire(changements); err != nil {
		return 0, err
	}
	if len(changements) > 0 {
		return aRegarder, nil
	}
	return rienDeNeuf, nil
}

// comparerDeux dit ce qui change d'une référence à l'autre, liste des chemins comprise. scripts/reference.sh s'en sert
// pour faire accepter EXACTEMENT la photo qui deviendra la référence : comparer au disque, puis photographier après le
// « oui », laisserait passer ce qui change entre les deux.
func comparerDeux(ancienne, nouvelle string, sortie io.Writer) (int, error) {
	a, err := photo.Lire(ancienne)
	if err != nil {
		return 0, fmt.Errorf("%s : %w", ancienne, err)
	}
	b, err := photo.Lire(nouvelle)
	if err != nil {
		return 0, fmt.Errorf("%s : %w", nouvelle, err)
	}
	listeChange := false
	// Un chemin retiré de la liste rend gardien aveugle, et rien d'autre ne le montrerait s'il est absent du disque.
	for _, l := range []struct {
		texte       string
		dans, parmi []string
	}{{"plus surveillé", a.Chemins, b.Chemins}, {"surveillé en plus", b.Chemins, a.Chemins}} {
		for _, c := range l.dans {
			if !slices.Contains(l.parmi, c) {
				fmt.Fprintf(sortie, "%s : %s\n", l.texte, photo.Lisible(c))
				listeChange = true
			}
		}
	}
	changements := photo.Comparer(a.Etats, b.Etats)
	if err := (&rapport{sortie: sortie}).ecrire(changements); err != nil {
		return 0, err
	}
	if listeChange || len(changements) > 0 {
		return aRegarder, nil
	}
	return rienDeNeuf, nil
}

// rapport dit les changements : une ligne chacun sur la sortie, et dans le journal s'il y en a un (sinon j est nil).
type rapport struct {
	sortie io.Writer
	j      *journal
}

func (r *rapport) ecrire(changements []photo.Changement) error {
	// Tout est affiché avant d'écrire : un disque plein ne cache pas la fin de la liste. Et l'inverse : une sortie fermée
	// n'empêche pas d'écrire dans le journal. Dans les deux cas, l'erreur remonte.
	var errSortie error
	for _, c := range changements {
		if _, err := fmt.Fprintln(r.sortie, c); err != nil {
			errSortie = fmt.Errorf("sortie : %w", err)
			break
		}
	}
	for _, c := range changements {
		if r.j == nil {
			break
		}
		if err := r.j.ecrire(c); err != nil {
			return errors.Join(errSortie, fmt.Errorf("journal : %w", err))
		}
	}
	return errSortie
}
