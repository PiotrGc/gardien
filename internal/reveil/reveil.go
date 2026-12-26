// Paquet reveil : prévenir dès que quelque chose bouge dans un dossier, avec inotify, le mécanisme du noyau Linux.
// Utilisé par : suivi.go.
//
// Il dit seulement « regarde », jamais ce qui a changé : inotify peut perdre des événements, et ne voit pas un
// dossier créé puis rempli avant qu'on ait eu le temps de le surveiller. La vérité vient toujours d'une nouvelle
// photo. Une erreur ici retarde une alerte jusqu'au contrôle périodique, elle ne la fait pas disparaître.
package reveil

import (
	"encoding/binary"
	"os"
	"strings"
	"sync"
	"syscall"
)

// masque liste ce qui réveille : écrire, changer les droits, créer, supprimer, renommer. Pas « lire » : les propres
// lectures de gardien le réveilleraient sans fin.
const masque = syscall.IN_MODIFY | syscall.IN_ATTRIB | syscall.IN_CREATE | syscall.IN_DELETE | syscall.IN_MOVED_FROM |
	syscall.IN_MOVED_TO | syscall.IN_DELETE_SELF | syscall.IN_MOVE_SELF | syscall.IN_ONLYDIR

// tailleEntete est celle de struct inotify_event : wd, mask, cookie, len, quatre entiers de 32 bits.
const tailleEntete = 16

// Reveil surveille des dossiers. Signal reçoit une valeur quand il faut regarder ; dix événements rapprochés n'en
// donnent qu'une. Panne reçoit une erreur si inotify s'arrête : plus aucun signal ne viendra.
type Reveil struct {
	Signal chan struct{}
	Panne  chan error

	fd int
	f  *os.File // le même fd : os.File sait attendre dessus et se débloquer à la fermeture

	mu   sync.Mutex
	noms map[int32]map[string]bool // par dossier surveillé : les noms qui comptent ; nil = tous
}

// Nouveau démarre la lecture des événements, jusqu'à Fermer.
func Nouveau() (*Reveil, error) {
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		return nil, os.NewSyscallError("inotify_init1", err)
	}
	r := &Reveil{Signal: make(chan struct{}, 1), Panne: make(chan error, 1), fd: fd, f: os.NewFile(uintptr(fd), "inotify"), noms: map[int32]map[string]bool{}}
	go r.ecouter()
	return r, nil
}

// Fermer arrête tout et rend les ressources au noyau.
func (r *Reveil) Fermer() error { return r.f.Close() }

// Dossier surveille tout ce qui se passe dans un dossier (pas dans ses sous-dossiers : inotify ne descend pas). Rend
// true si ce dossier ne l'était pas encore. Un lien symbolique est refusé.
func (r *Reveil) Dossier(chemin string) (bool, error) {
	return r.ajouter(chemin, masque|syscall.IN_DONT_FOLLOW, "")
}

// Nom surveille un seul nom dans un dossier : pour un fichier de la liste comme ~/.bashrc, le reste de ~ ne compte
// pas. On surveille le dossier et pas le fichier : beaucoup d'éditeurs remplacent le fichier par un neuf.
func (r *Reveil) Nom(dossier, nom string) (bool, error) {
	return r.ajouter(dossier, masque, nom)
}

// ajouter pose la surveillance. Le noyau rend le même numéro (wd) pour un dossier déjà surveillé.
func (r *Reveil) ajouter(dossier string, m uint32, nom string) (bool, error) {
	r.mu.Lock() // tenu pendant l'appel : un événement ne doit pas arriver avant que son dossier soit noté
	defer r.mu.Unlock()
	wd, err := syscall.InotifyAddWatch(r.fd, dossier, m)
	if err != nil {
		return false, err
	}
	noms, connu := r.noms[int32(wd)]
	switch {
	case connu && (noms == nil || noms[nom]):
		return false, nil
	case nom == "":
		r.noms[int32(wd)] = nil
	case !connu:
		r.noms[int32(wd)] = map[string]bool{nom: true}
	default:
		noms[nom] = true
	}
	return true, nil
}

// ecouter lit les événements jusqu'à la fermeture.
func (r *Reveil) ecouter() {
	tampon := make([]byte, 64<<10) // le noyau n'y met que des événements entiers
	for {
		n, err := r.f.Read(tampon)
		if err != nil {
			r.Panne <- err // une place : jamais bloqué, même si plus personne n'écoute
			return
		}
		if r.compte(tampon[:n]) {
			select {
			case r.Signal <- struct{}{}:
			default: // un signal attend déjà
			}
		}
	}
}

// compte dit si l'un de ces événements concerne ce qui est surveillé, et oublie les dossiers disparus.
func (r *Reveil) compte(evenements []byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	oui := false
	for len(evenements) >= tailleEntete {
		wd := int32(binary.NativeEndian.Uint32(evenements))
		m := binary.NativeEndian.Uint32(evenements[4:])
		fin := tailleEntete + int(binary.NativeEndian.Uint32(evenements[12:]))
		if fin > len(evenements) {
			return true // ne devrait pas arriver ; dans le doute, on regarde
		}
		nom := strings.TrimRight(string(evenements[tailleEntete:fin]), "\x00") // complété par des zéros
		evenements = evenements[fin:]
		noms, connu := r.noms[wd]
		switch {
		case m&syscall.IN_Q_OVERFLOW != 0: // file pleine : des événements sont perdus, on regarde tout
			oui = true
		case m&syscall.IN_IGNORED != 0: // le dossier n'existe plus ; son numéro ne resservira pas
			delete(r.noms, wd)
			oui = true
		case connu && (noms == nil || nom == "" || noms[nom]): // nom vide : c'est le dossier lui-même
			oui = true
		}
	}
	return oui
}
