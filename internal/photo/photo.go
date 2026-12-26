// Paquet photo : l'état d'une liste de fichiers à un instant donné, et la comparaison de deux états.
// Utilisé par : main.go.
//
// Il ne fait que lire, et ne garde jamais le contenu d'un fichier, seulement son empreinte. Rien n'est ignoré en
// silence : un fichier illisible a un Etat avec une Erreur.
//
// Un attaquant peut écrire dans les dossiers surveillés PENDANT la lecture, d'où trois précautions :
//   - un lien symbolique n'est jamais suivi : on note sa cible, on ne lit pas ce qu'il y a au bout ;
//   - on descend de dossier ouvert en dossier ouvert (os.Root), sans repartir du chemin complet : remplacer un
//     dossier du milieu par un lien ne nous emmène pas ailleurs ;
//   - ce qui est ouvert est comparé à ce qui avait été vu (même inode), et la date de changement est revérifiée
//     après la lecture. Si ça ne colle pas, on recommence, puis on le signale.
package photo

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

// Les types d'un Etat.
const (
	Fichier = "fichier"
	Dossier = "dossier"
	Lien    = "lien"
	Special = "special" // tube, socket, périphérique : jamais ouvert, l'ouvrir peut bloquer ou agir
)

const (
	maxEssais = 3    // lectures d'un fichier qui change pendant qu'on le lit
	maxChemin = 4096 // la limite de Linux pour un chemin donné d'un bloc ; au-delà, c'est fait exprès
)

// maxTaille borne ce qu'on lit d'un fichier (1 Gio) : un fichier géant déposé exprès bloquerait la surveillance.
// maxTotal borne ce qu'on lit pour UN chemin de la liste (20 Gio) : mille gros fichiers creux ne coûtent rien à créer,
// mais des heures à lire. Chaque chemin a son propre total : un dossier piégé ne prive pas les autres.
// maxEntrees borne de même le nombre de fichiers d'un chemin de la liste, pour ne pas remplir la mémoire.
// Des variables, pour que les tests les baissent.
var (
	maxEntrees       = 500_000
	maxTaille  int64 = 1 << 30
	maxTotal   int64 = 20 << 30
)

var (
	errChange   = errors.New("change pendant la lecture")
	errTropGros = errors.New("trop gros pour être lu")
	errTrop     = errors.New("trop de fichiers")
	errTotal    = errors.New("trop de données à lire")
	errLong     = errors.New("chemin trop long")
)

// Etat est ce qu'on retient d'un fichier. Tous ses champs se comparent avec == : deux Etat égaux = rien n'a changé.
type Etat struct {
	Type   string `json:"type,omitempty"`
	Droits string `json:"droits,omitempty"` // en octal, setuid compris : « 0644 », « 4755 »
	UID    uint32 `json:"uid"`
	GID    uint32 `json:"gid"`
	Taille int64  `json:"taille,omitempty"` // fichiers seulement : celle d'un dossier bouge avec son contenu
	SHA256 string `json:"sha256,omitempty"`
	Cible  string `json:"cible,omitempty"`  // d'un lien symbolique, passée par Lisible
	Erreur string `json:"erreur,omitempty"` // pourquoi on n'a pas pu lire ; le reste est alors incomplet
	// Ctime est la date de changement, seulement s'il y a une Erreur : sans empreinte, c'est tout ce qui montre qu'un
	// fichier illisible a encore été modifié.
	Ctime int64 `json:"ctime,omitempty"`
}

// Lisible échappe un nom de fichier : retour à la ligne, code de terminal, inversion de texte, octet non UTF-8.
// Sous Linux, un nom peut contenir tout sauf « / » et zéro : affiché tel quel, il pourrait effacer l'écran ou
// fabriquer une fausse ligne. Deux noms différents donnent toujours deux textes différents, et Reel fait l'inverse.
func Lisible(nom string) string {
	q := strconv.Quote(nom)
	return q[1 : len(q)-1]
}

// Reel retrouve le vrai nom à partir de Lisible.
func Reel(lisible string) (string, error) {
	return strconv.Unquote(`"` + lisible + `"`)
}

// Prendre photographie chaque chemin (absolu), et tout ce que contient un dossier. La clé est le chemin passé par
// Lisible. Un chemin absent n'a pas d'entrée : c'est ce qui permet de voir une suppression, ou un ajout plus tard.
func Prendre(chemins []string) map[string]Etat {
	etats := map[string]Etat{}
	for _, chemin := range chemins {
		v := visite{etats: etats, reste: maxTotal}
		// Le dossier parent, lui, est ouvert normalement : ses liens éventuels sont le choix de celui qui écrit la liste.
		parent, err := os.OpenRoot(filepath.Dir(chemin) + seulementDossier)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			etats[Lisible(chemin)] = Etat{Erreur: raison(err)}
			continue
		}
		v.visiter(parent, filepath.Base(chemin), chemin)
		parent.Close()
	}
	return etats
}

// seulementDossier, ajouté à un nom, fait échouer l'ouverture de tout ce qui n'est pas un dossier. Sans lui, OpenRoot
// attendrait sans fin devant un tube mis à la place : un attaquant arrêterait la surveillance avec « mkfifo ».
const seulementDossier = "/."

// visite est le parcours d'un chemin de la liste.
type visite struct {
	etats map[string]Etat // celle de toute la photo
	reste int64           // octets qu'on accepte encore de lire
	vus   int             // fichiers et dossiers déjà visités
}

// visiter note l'état de « nom » dans le dossier ouvert d, puis descend dedans si c'est un dossier.
// chemin est le chemin complet : il sert de clé, jamais à ouvrir.
func (v *visite) visiter(d *os.Root, nom, chemin string) {
	var e Etat
	var info fs.FileInfo
	err := errChange
	for essai := 0; essai < maxEssais && errors.Is(err, errChange); essai++ {
		e, info, err = v.lire(d, nom)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return // disparu, peut-être entre la liste du dossier et maintenant
	}
	if err == nil && e.Type == Dossier {
		err = v.descendre(d, nom, chemin, info)
	}
	if err != nil {
		e.Erreur = raison(err)
		if info != nil {
			ctime := info.Sys().(*syscall.Stat_t).Ctim
			e.Ctime = ctime.Nano()
		}
	}
	v.etats[Lisible(chemin)] = e
}

// lire rend l'état d'un seul fichier, sans suivre de lien. info sert à reconnaître un dossier au moment de l'ouvrir.
func (v *visite) lire(d *os.Root, nom string) (Etat, fs.FileInfo, error) {
	info, err := d.Lstat(nom)
	if err != nil {
		return Etat{}, nil, err
	}
	st := info.Sys().(*syscall.Stat_t) // toujours ce type sous Linux
	e := Etat{Droits: fmt.Sprintf("%04o", st.Mode&0o7777), UID: st.Uid, GID: st.Gid}
	switch {
	case info.Mode().IsRegular():
		e.Type, e.Taille = Fichier, info.Size()
		e.SHA256, err = v.empreinte(d, nom, info)
	case info.IsDir():
		e.Type = Dossier
	case info.Mode()&fs.ModeSymlink != 0:
		e.Type = Lien
		var cible string
		cible, err = d.Readlink(nom)
		if errors.Is(err, syscall.EINVAL) { // ce n'est déjà plus un lien
			err = errChange
		}
		e.Cible = Lisible(cible)
	default:
		e.Type = Special
	}
	return e, info, err
}

// empreinte calcule le SHA-256 d'un fichier ordinaire, et vérifie qu'on a lu le bon, en entier, sans qu'il change.
func (v *visite) empreinte(d *os.Root, nom string, vu fs.FileInfo) (string, error) {
	if vu.Size() > maxTaille {
		return "", errTropGros
	}
	if vu.Size() > v.reste {
		return "", errTotal
	}
	// O_NONBLOCK : si un tube a pris la place du fichier, l'ouverture ne reste pas bloquée à attendre un écrivain.
	f, err := d.OpenFile(nom, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ELOOP) { // un lien a pris la place du fichier
		return "", errChange
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	if ouvert, err := f.Stat(); err != nil || !os.SameFile(vu, ouvert) {
		return "", errors.Join(errChange, err)
	}
	h := sha256.New()
	// LimitReader : un fichier qui grandit sans fin pendant la lecture ne nous retient pas.
	n, err := io.Copy(h, io.LimitReader(f, vu.Size()+1))
	v.reste -= n
	if err != nil {
		return "", err
	}
	// La date de changement (ctime) est posée par le noyau : contrairement à mtime, « touch » ne la falsifie pas.
	apres, err := f.Stat()
	if err != nil || n != vu.Size() || apres.Sys().(*syscall.Stat_t).Ctim != vu.Sys().(*syscall.Stat_t).Ctim {
		return "", errors.Join(errChange, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// descendre visite tout ce que contient le dossier « nom ».
func (v *visite) descendre(d *os.Root, nom, chemin string, vu fs.FileInfo) error {
	sous, err := d.OpenRoot(nom + seulementDossier)
	if err != nil {
		return err
	}
	defer sous.Close()
	// OpenRoot suit un lien qui aurait pris la place du dossier : on vérifie que c'est bien celui qu'on a vu.
	if ouvert, err := sous.Stat("."); err != nil || !os.SameFile(vu, ouvert) {
		return errors.Join(errChange, err)
	}
	f, err := sous.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		// Par paquets : un dossier de dix millions de noms ne remplit pas la mémoire avant qu'on les compte.
		noms, err := f.Readdirnames(1024)
		for _, n := range noms {
			if v.vus++; v.vus > maxEntrees {
				return errTrop
			}
			if len(chemin)+1+len(n) > maxChemin {
				return errLong
			}
			v.visiter(sous, n, filepath.Join(chemin, n))
		}
		if err == io.EOF { // la fin normale ; toute autre erreur veut dire que la liste est incomplète
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// raison rend la cause d'une erreur sans le chemin : os le met dans ses messages, sans l'échapper.
func raison(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}
