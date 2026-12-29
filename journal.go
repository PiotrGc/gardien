// Le journal : une ligne JSON par changement, pour Sonde, et un signe de vie régulier avec -suivre. Lisible par son seul
// propriétaire, borné en taille.
//
//	{"ts":"2026-12-26T17:00:00.123Z","action":"modifie","chemin":"/home/exemple/.ssh/config","type":"fichier","champs":["contenu","droits"],"droits_avant":"0600","droits":"0644"}
//	{"ts":"2026-12-26T17:05:00.123Z","action":"en_vie"}
//
// Il ne contient jamais le contenu d'un fichier, ni son empreinte : celle d'un secret très court (un code à quatre
// chiffres) se retrouve en essayant toutes les possibilités. Les empreintes restent dans la référence.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/PiotrGc/gardien/internal/photo"
)

const (
	maxJournal = 10 << 20 // au-delà, le fichier est renommé en « .1 » : 20 Mo au plus sur le disque
	// maxChemin coupe un chemin géant : Sonde jette les lignes de plus de 64 Kio, et il suffirait sinon de dossiers
	// très profonds pour qu'un ajout ne soit jamais vu. JSON écrit un octet en 6 au pire : deux chemins font 49 Kio.
	maxChemin = 4096
	// enVie est l'action du signe de vie. Sans lui, « rien à signaler » et « gardien arrêté ou gelé » se ressemblent.
	enVie = "en_vie"
)

// ligneJournal est un changement, ou un signe de vie (heure et action seulement). Sonde dépend de ces noms de champs : ne
// pas les renommer.
type ligneJournal struct {
	Heure       string   `json:"ts"`               // UTC, à la milliseconde : l'heure où gardien l'a VU
	Action      string   `json:"action"`           // ajoute, modifie, supprime, illisible, en_vie
	Chemin      string   `json:"chemin,omitempty"` // passé par photo.Lisible, coupé à maxChemin ; absent d'un signe de vie
	Type        string   `json:"type,omitempty"`
	Champs      []string `json:"champs,omitempty"`
	DroitsAvant string   `json:"droits_avant,omitempty"`
	Droits      string   `json:"droits,omitempty"`
	Cible       string   `json:"cible,omitempty"` // d'un lien symbolique
	Raison      string   `json:"raison,omitempty"`
}

// journal écrit dans un fichier et le fait tourner. Même principe que celui de Racine ; Sonde sait suivre le
// renommage. Utilisé par une seule goroutine, donc sans verrou.
type journal struct {
	chemin    string
	maxOctets int64
	f         *os.File
	taille    int64
}

// ouvrirJournal reprend le fichier à la fin, ou le crée. Il doit être un fichier ordinaire, à moi et fermé aux autres :
// un lien posé à sa place ferait écrire gardien dans un autre de mes fichiers.
func ouvrirJournal(chemin string, maxOctets int64) (*journal, error) {
	f, err := os.OpenFile(chemin, os.O_CREATE|os.O_APPEND|os.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	if !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.Join(fmt.Errorf("%q doit être un fichier ordinaire, à moi et fermé aux autres (chmod 600)", chemin), f.Close())
	}
	return &journal{chemin, maxOctets, f, info.Size()}, nil
}

// ecrire ajoute un changement. Une erreur (disque plein…) remonte : un changement perdu doit se savoir.
func (j *journal) ecrire(c photo.Changement) error {
	etat := c.Apres
	if c.Action == photo.Supprime {
		etat = c.Avant // ce qu'était le fichier disparu
	}
	l := ligneJournal{Action: c.Action, Chemin: couper(c.Chemin), Type: etat.Type, Champs: c.Champs, Droits: etat.Droits,
		Cible: couper(etat.Cible), Raison: etat.Erreur}
	if c.Avant.Droits != etat.Droits {
		l.DroitsAvant = c.Avant.Droits
	}
	return j.ajouter(l)
}

// ajouter met l'heure et écrit la ligne, en faisant tourner le journal s'il est plein.
func (j *journal) ajouter(l ligneJournal) error {
	l.Heure = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	texte, err := json.Marshal(l)
	if err != nil {
		return err
	}
	texte = append(texte, '\n')
	if j.taille > 0 && j.taille+int64(len(texte)) > j.maxOctets {
		if err := os.Rename(j.chemin, j.chemin+".1"); err != nil {
			return err
		}
		neuf, err := ouvrirJournal(j.chemin, j.maxOctets)
		if err != nil {
			return err
		}
		j.f.Close()
		*j = *neuf
	}
	n, err := j.f.Write(texte)
	j.taille += int64(n)
	return err
}

// couper raccourcit un chemin trop long et le montre par « … ».
func couper(chemin string) string {
	if len(chemin) <= maxChemin {
		return chemin
	}
	return strings.ToValidUTF8(chemin[:maxChemin], "") + "…"
}

// horsSurveillance refuse un journal placé dans ce qui est surveillé : chaque ligne écrite serait un changement, qui
// ferait écrire une ligne, sans fin. Les liens des dossiers parents sont résolus avant de comparer.
func horsSurveillance(fichier string, surveilles []string) error {
	absolu, err := filepath.Abs(fichier)
	if err != nil {
		return err
	}
	reel := resoudre(absolu)
	for _, s := range surveilles {
		if s = resoudre(s); reel == s || strings.HasPrefix(reel, s+"/") {
			return fmt.Errorf("%q est dans %q, qui est surveillé : le mettre ailleurs", fichier, s)
		}
	}
	return nil
}

// resoudre suit les liens du dossier parent, pas celui du fichier lui-même. Parent absent : chemin rendu tel quel.
func resoudre(chemin string) string {
	parent, err := filepath.EvalSymlinks(filepath.Dir(chemin))
	if err != nil {
		return chemin
	}
	return filepath.Join(parent, filepath.Base(chemin))
}
