// Le fichier de référence : la photo de départ, en JSON, et la liste des chemins à surveiller.
//
// Limite : celui qui peut modifier la référence peut cacher ses changements. Gardien refuse une référence que
// d'autres comptes peuvent écrire, mais un attaquant qui a MON compte la réécrit comme il veut (voir docs/DETAILS.md).
package photo

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// format change si une vieille référence n'est plus comparable.
const format = 1

// Reference est le contenu du fichier. Chemins : ce qui était demandé, pour voir aussi ce qui apparaît plus tard.
type Reference struct {
	Format  int             `json:"format"`
	Date    time.Time       `json:"date"`
	Chemins []string        `json:"chemins"` // passés par Lisible
	Etats   map[string]Etat `json:"etats"`
}

// LireListe lit la liste des chemins : un par ligne, « # » pour un commentaire. Ils doivent être absolus : relatifs,
// ils dépendraient du dossier d'où on lance Gardien.
func LireListe(fichier string) ([]string, error) {
	texte, err := os.ReadFile(fichier)
	if err != nil {
		return nil, err
	}
	var chemins []string
	for i, ligne := range strings.Split(string(texte), "\n") {
		ligne = strings.TrimSpace(ligne)
		if ligne == "" || strings.HasPrefix(ligne, "#") {
			continue
		}
		if err := verifier(ligne); err != nil {
			return nil, fmt.Errorf("ligne %d : %w", i+1, err)
		}
		chemins = append(chemins, filepath.Clean(ligne))
	}
	if len(chemins) == 0 {
		return nil, errors.New("aucun chemin dans la liste")
	}
	return chemins, nil
}

// verifier refuse un chemin relatif, et « / » : tout le disque, /proc compris, n'est pas un choix raisonnable.
func verifier(chemin string) error {
	if !filepath.IsAbs(chemin) || filepath.Clean(chemin) == "/" {
		return fmt.Errorf("%q : il faut un chemin absolu, autre que /", chemin)
	}
	return nil
}

// Ecrire crée la référence, lisible par son seul propriétaire (une empreinte permet de deviner un contenu très
// court). O_EXCL : jamais par-dessus une autre, ni à travers un lien ; refaire une référence est un geste voulu.
func Ecrire(fichier string, chemins []string, etats map[string]Etat) error {
	r := Reference{Format: format, Date: time.Now().UTC().Truncate(time.Second), Etats: etats}
	for _, c := range chemins {
		r.Chemins = append(r.Chemins, Lisible(c))
	}
	texte, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(fichier, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(texte, '\n'))
	// Sync : sur le disque avant de dire « c'est fait ». Une référence à moitié écrite serait refusée à la lecture.
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(fichier))
	}
	return nil
}

// Lue est une référence relue : ses chemins réels, ses états, et l'empreinte des octets d'où ils viennent.
type Lue struct {
	Chemins []string
	Etats   map[string]Etat
	SHA256  string
}

// Lire relit une référence. Tout écart est une erreur : comparer avec une référence abîmée dirait « rien n'a changé »
// à tort. L'empreinte est calculée sur les octets mêmes qui sont décodés : relire le fichier pour la calculer
// laisserait le temps de l'échanger, et de faire annoncer la bonne empreinte pour une autre référence.
func Lire(fichier string) (*Lue, error) {
	f, err := os.OpenFile(fichier, os.O_RDONLY|syscall.O_NONBLOCK, 0) // ne pas attendre devant un tube
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	// Le propriétaire d'un fichier peut toujours le réécrire, quels que soient ses droits : moi ou root, personne d'autre.
	if uid := info.Sys().(*syscall.Stat_t).Uid; !deConfiance(uid) || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("la référence appartient à un autre compte (UID %d), ou n'est pas un fichier ordinaire", uid)
	}
	if info.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("référence modifiable par d'autres comptes (%04o) : chmod 600, et vérifier qui a pu y écrire", info.Mode().Perm())
	}
	texte, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	var r Reference
	d := json.NewDecoder(bytes.NewReader(texte))
	d.DisallowUnknownFields()
	if err := d.Decode(&r); err != nil {
		return nil, fmt.Errorf("référence illisible : %w", err)
	}
	if r.Format != format || len(r.Chemins) == 0 || r.Etats == nil {
		return nil, errors.New("référence incomplète ou d'un autre format")
	}
	somme := sha256.Sum256(texte)
	lue := &Lue{Etats: r.Etats, SHA256: hex.EncodeToString(somme[:])}
	for _, c := range r.Chemins {
		reel, err := Reel(c)
		if err == nil {
			err = verifier(reel)
		}
		if err != nil {
			return nil, fmt.Errorf("référence : chemin invalide : %w", err)
		}
		lue.Chemins = append(lue.Chemins, reel)
	}
	return lue, nil
}

// deConfiance dit si ce compte a le droit de posséder la référence.
func deConfiance(uid uint32) bool {
	return uid == 0 || uid == uint32(os.Geteuid())
}
