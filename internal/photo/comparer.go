// La comparaison de deux photos : ce qui a été ajouté, modifié, supprimé, ou qu'on n'arrive plus à lire.
package photo

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Les actions d'un Changement.
const (
	Ajoute    = "ajoute"
	Modifie   = "modifie"
	Supprime  = "supprime"
	Illisible = "illisible"
)

// Changement est une différence entre deux photos, pour un chemin (déjà passé par Lisible).
type Changement struct {
	Chemin string
	Action string
	Champs []string // ce qui diffère, pour « modifie » : contenu, droits, proprietaire…
	Avant  Etat     // vide pour un ajout
	Apres  Etat     // vide pour une suppression
}

// Comparer rend les différences, triées par chemin. Un fichier illisible est TOUJOURS signalé, même s'il l'était
// déjà : personne ne peut dire s'il a changé.
//
// Quand un dossier devient illisible, ses fichiers ne sont pas « supprimés », on ne les voit plus. Le dossier est
// signalé une fois, et leur dernier état connu est recopié dans apres : s'il redevient lisible, on compare avec lui.
func Comparer(avant, apres map[string]Etat) []Changement {
	var liste []Changement
	for chemin, a := range avant {
		if _, present := apres[chemin]; present {
			continue
		}
		if cache(chemin, apres) {
			// Borné : sinon, remplir puis fermer des dossiers l'un après l'autre ferait grossir la mémoire sans fin. Un état
			// qu'on ne peut plus garder est signalé : oublié en silence, sa suppression ne se verrait jamais.
			if len(apres) < maxEntrees {
				apres[chemin] = a
			} else {
				liste = append(liste, Changement{Chemin: chemin, Action: Illisible, Avant: a, Apres: Etat{Type: a.Type, Erreur: "perdu de vue"}})
			}
			continue
		}
		liste = append(liste, Changement{Chemin: chemin, Action: Supprime, Avant: a})
	}
	for _, chemin := range slices.Sorted(maps.Keys(apres)) {
		b := apres[chemin]
		a, present := avant[chemin]
		c := Changement{Chemin: chemin, Avant: a, Apres: b}
		switch {
		case b.Erreur != "" && !(present && a == b && cache(chemin, apres)):
			c.Action = Illisible
		case !present:
			c.Action = Ajoute
		case a != b:
			c.Action, c.Champs = Modifie, differences(a, b)
		default:
			continue
		}
		liste = append(liste, c)
	}
	slices.SortFunc(liste, func(x, y Changement) int { return strings.Compare(x.Chemin, y.Chemin) })
	return liste
}

// cache dit si un dossier au-dessus de chemin est illisible. Un nom échappé ne contient jamais de « / » en plus.
func cache(chemin string, etats map[string]Etat) bool {
	for i := strings.LastIndexByte(chemin, '/'); i > 0; i = strings.LastIndexByte(chemin[:i], '/') {
		if etats[chemin[:i]].Erreur != "" {
			return true
		}
	}
	return false
}

// differences nomme les champs qui ont changé. Si le type change (fichier remplacé par un lien…), le reste n'a plus
// de sens : seul « type » est rendu.
func differences(a, b Etat) []string {
	if a.Type != b.Type {
		return []string{"type"}
	}
	var champs []string
	for _, c := range []struct {
		nom     string
		differe bool
	}{
		{"contenu", a.SHA256 != b.SHA256},
		{"cible", a.Cible != b.Cible},
		{"droits", a.Droits != b.Droits},
		{"proprietaire", a.UID != b.UID},
		{"groupe", a.GID != b.GID},
		{"taille", a.Taille != b.Taille},
		{"lisible", a.Erreur != b.Erreur},
	} {
		if c.differe {
			champs = append(champs, c.nom)
		}
	}
	return champs
}

// String rend une ligne pour le terminal. Aucun octet venu d'un nom de fichier n'y est brut (voir Lisible).
func (c Changement) String() string {
	switch {
	case c.Action == Illisible:
		return fmt.Sprintf("%-9s %s (%s)", c.Action, c.Chemin, c.Apres.Erreur)
	case c.Action != Modifie:
		return fmt.Sprintf("%-9s %s", c.Action, c.Chemin)
	}
	detail := strings.Join(c.Champs, ", ")
	if slices.Contains(c.Champs, "droits") {
		detail += " : " + c.Avant.Droits + " → " + c.Apres.Droits
	}
	return fmt.Sprintf("%-9s %s (%s)", c.Action, c.Chemin, detail)
}
