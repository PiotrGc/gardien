// La surveillance en continu (option -suivre) : inotify réveille gardien, une nouvelle photo dit ce qui a changé.
// Un contrôle périodique refait la même chose sans attendre de réveil, pour ce qu'inotify ne voit pas. Il se termine par
// un signe de vie dans le journal : c'est son absence qui montre un gardien arrêté ou gelé.
package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/PiotrGc/gardien/internal/photo"
	"github.com/PiotrGc/gardien/internal/reveil"
)

// pause laisse finir une rafale (un éditeur écrit, renomme, change les droits) avant de regarder. Elle borne aussi le
// travail : un attaquant qui écrit sans arrêt provoque une photo par seconde au plus.
const pause = time.Second

// suivre signale d'abord tout ce qui diffère de la référence, puis chaque nouveau changement une seule fois, jusqu'à
// l'annulation de ctx. Relancé, il reprend depuis la référence : il redit donc ce qui en diffère encore.
func suivre(ctx context.Context, chemins []string, avant map[string]photo.Etat, periode time.Duration, r *rapport, erreurs io.Writer) error {
	rev, err := reveil.Nouveau()
	if err != nil {
		return err
	}
	defer rev.Fermer()
	p := poseur{rev, erreurs, map[string]bool{}}
	// Une horloge que les réveils ne repoussent pas : sinon, écrire sans arrêt dans un dossier surveillé ferait taire le
	// signe de vie, et donnerait une fausse alerte.
	controle := time.NewTicker(periode)
	defer controle.Stop()
	signe := true // dès le démarrage, puis après chaque contrôle périodique
	for premier := true; ; premier = false {
		apres := p.photographier(chemins)
		var nouveaux []photo.Changement
		for _, c := range photo.Comparer(avant, apres) {
			if premier || c.Avant != c.Apres { // un fichier resté illisible, et pas touché depuis, a déjà été signalé
				nouveaux = append(nouveaux, c)
			}
		}
		if err := r.ecrire(nouveaux); err != nil {
			return err
		}
		avant = apres
		// Écrit ici, et pas par une tâche à part : il prouve qu'une photo entière vient d'être prise, comparée et dite. Une
		// tâche à part dirait encore « en vie » pendant que la surveillance est bloquée.
		if signe && r.j != nil {
			if err := r.j.ajouter(ligneJournal{Action: enVie}); err != nil {
				return fmt.Errorf("journal : %w", err)
			}
			signe = false
		}
		if premier {
			fmt.Fprintf(erreurs, "gardien : %d fichiers et dossiers surveillés\n", len(apres))
		}

		select {
		case <-ctx.Done():
			return nil
		case err := <-rev.Panne:
			return fmt.Errorf("inotify : %w", err)
		case <-controle.C:
			signe = true
		case <-rev.Signal:
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(pause):
			}
			// Le signal arrivé pendant la pause est vidé AVANT la photo : ce qui bouge pendant la photo en laissera un neuf.
			select {
			case <-rev.Signal:
			default:
			}
		}
	}
}

// poseur prend des photos en surveillant tous les dossiers qu'il y voit.
type poseur struct {
	rev     *reveil.Reveil
	erreurs io.Writer
	dits    map[string]bool // erreurs déjà affichées : une fois suffit
}

// photographier rend une photo dont chaque dossier était déjà surveillé AVANT d'être lu : ce qui change ensuite
// réveillera gardien. Si un dossier vient seulement d'être surveillé, il a pu changer entre les deux : on recommence.
// Trois fois au plus, contre un attaquant qui crée des dossiers sans arrêt ; le contrôle périodique fait le reste.
func (p *poseur) photographier(chemins []string) map[string]photo.Etat {
	for _, c := range chemins { // le dossier parent, pour voir un chemin absent apparaître
		p.noter(filepath.Dir(c))(p.rev.Nom(filepath.Dir(c), filepath.Base(c)))
	}
	var etats map[string]photo.Etat
	for range 3 {
		etats = photo.Prendre(chemins)
		neufs := 0
		for lisible, e := range etats {
			if e.Type != photo.Dossier {
				continue
			}
			if chemin, err := photo.Reel(lisible); err == nil && p.noter(chemin)(p.rev.Dossier(chemin)) {
				neufs++
			}
		}
		if neufs == 0 {
			break
		}
	}
	return etats
}

// noter affiche une fois l'échec d'une surveillance (limite du noyau atteinte, dossier absent ou fermé) : pour ce
// dossier, gardien ne verra un changement qu'au contrôle périodique.
func (p *poseur) noter(dossier string) func(bool, error) bool {
	return func(neuf bool, err error) bool {
		if err != nil && !p.dits[dossier] {
			p.dits[dossier] = true
			fmt.Fprintf(p.erreurs, "gardien : %s : pas de surveillance immédiate (%v), contrôle périodique seulement\n", photo.Lisible(dossier), err)
		}
		return neuf
	}
}
