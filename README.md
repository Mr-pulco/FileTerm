# FileTerm

Explorateur de fichiers TUI (Terminal User Interface) écrit en Go avec [Bubble Tea v2](https://charm.land/bubbletea/v2) et [Lip Gloss v2](https://charm.land/lipgloss/v2), conçu pour offrir l'ergonomie d'un explorateur graphique directement dans le terminal (souris complète, glisser-déposer, double panneau, éditeur de code, SFTP).

## Fonctionnalités

- **Navigation souris & clavier** : clic, double-clic, `Ctrl+Clic` / `Shift+Clic` (multi-sélection), molette, menu contextuel au clic droit avec sous-menus, breadcrumbs cliquables, historique Précédent/Suivant par panneau, et navigation clavier dans la barre latérale (`Shift+Tab` / `Alt+0`).
- **Double panneau (Split) & Onglets** : mode double panneau (`s`), onglets multiples par panneau (`Ctrl+T` / `Ctrl+W`), interversion des panneaux par glisser-déposer sur la bordure supérieure ou l'en-tête, et redimensionnement dynamique à la souris (glisser sur les bordures) ou au clavier (`[ / ]`, `< / >`).
- **Glisser-déposer (Drag & Drop)** : déplacer (`Glisser`) ou copier (`Ctrl+Glisser`) des fichiers/dossiers entre panneaux, vers un sous-dossier, un segment de breadcrumb, la barre latérale ou une connexion SFTP.
- **Barre latérale** : Accès rapide (incluant la **Corbeille** Windows), lecteurs logiques (`C:\`, etc.), **Favoris** persistants (`favorites.json`) et connexions **SFTP/SSH** (`sftp.json`) avec indicateur d'état actif (`●` vert).
- **Opérations fichiers & archives** :
  - Copier, couper, coller et transferts SFTP asynchrones avec **barre de progression** et annulation (`Échap`).
  - **Historique Undo (`Ctrl+Z`)** : annule le dernier renommage, déplacement, copie, création ou envoi à la Corbeille.
  - **Navigation & édition intra-archive comme un dossier (`archive://`)** : ouvrez `.zip`, `.tar`, `.tar.gz`, `.tgz` avec `Entrée` ou double-clic exactement comme un dossier classique — parcourez l'arborescence, éditez et sauvegardez les fichiers internes (`F4`/`e` + `Ctrl+S`), ajoutez des fichiers (copier-coller ou glisser-déposer), renommez (`F2`), supprimez (`Suppr` avec confirmation) ou extrayez vers l'autre panneau sans décompresser manuellement.
  - Surveillance temps réel (`fsnotify`) rafraîchissant automatiquement les panneaux lors de modifications externes.
  - Renommer (`F2`), renommage en masse sur multi-sélection (`F2`), nouveau dossier (`F7`), nouveau fichier (`Ctrl+N` / `F6`).
  - Suppression vers la Corbeille Windows (`Suppr` / `F8`) ou suppression définitive (`Shift+Suppr`).
  - Compression vers `.zip`, `.tar`, `.tar.gz`, `.7z`, extraction (`Extraire ici` / `Extraire vers dossier`) et aperçu du contenu d'archive.
  - Propriétés détaillées (`Alt+Entrée`) avec taille récursive, empreintes `SHA-256` / `SHA-512` (vérification `v`), déblocage Windows `Zone.Identifier` (`z`), métadonnées **EXIF** et modification des permissions (`chmod` octal via `c` ou menu contextuel).
  - **Aperçu enrichi (`p`)** : rendu Sixel haute résolution pour images & **PDF multipage** (`Alt+PgUp`/`PgDn`), aperçu `.docx`/`.doc`, tableaux alignés `.xlsx`/`.csv`/`.tsv`, métadonnées **EXIF/RAW**, formatage JSON et coloration syntaxique multi-langages.
  - **Palette de commandes (`Ctrl+Shift+P` / `F1`)** : accès rapide flou à toutes les actions, thèmes, favoris et profils SFTP.
  - **Tiroir terminal persistant (`Ctrl+J` / `Ctrl+\``)** : session PowerShell intégrée en bas de fenêtre, synchronisée avec le dossier actif.
  - **Persistance de session (`session.json`)** : sauvegarde et restaure les onglets, chemins des panneaux, proportions du split et état de la barre latérale.
  - `Ouvrir avec` (dialogue système Windows, éditeurs détectés, commande personnalisée).
- **Éditeur de code intégré (`F4` / `e`)** :
  - Édition de fichiers locaux, **distants SFTP** (`sftp://...`) **et intra-archive** (`archive://...`, sauvegarde directe dans `.zip`/`.tar.gz`).
  - Coloration syntaxique multi-langages (`.go`, `.js`/`.ts`, `.py`, `.json`, `.ps1`, `.bat`/`.cmd`, `.sh`, `.md`, `.yaml`/`.ini`).
  - Fermeture automatique des délimiteurs (`()`, `{}`, `[]`, `""`, `''`, `` `` ``), saut intelligent, indentation automatique et expansion de bloc `{|}` sur `Entrée`.
  - `Ctrl+Z` / `Ctrl+Y` (Undo/Redo), `Ctrl+F` / `Ctrl+H` (Rechercher/Remplacer), `Ctrl+D` (dupliquer ligne), `Ctrl+K` / `Alt+:` (commenter), `Ctrl+O` / `Alt+O` (panneau droit Symboles & Variables), `Ctrl+Space` (autocomplétion), `Ctrl+S` (sauvegarder, préservation `CRLF`/`LF`).
- **Exécution dans un nouveau terminal (`x`)** : lance `.ps1`, `.py`, `.go`, `.js`, `.ts`, `.bat`, `.cmd`, `.sh`, `.rb`, `.pl`, `.exe` dans une nouvelle fenêtre Windows Terminal en conservant le profil par défaut.
- **Recherche rapide récursive (`Ctrl+F` / `Ctrl+P` / `F3`)** : parcours concurrent multi-workers avec annulation instantanée, mode **Nom** (fuzzy/scoring) ou **Contenu** (`Tab`).
- **Outils intégrés** :
  - **SFTP / SSH (`Ctrl+G`)** : gestionnaire de profils (ajout, modification, suppression, agent SSH `openssh-ssh-agent` / `SSH_AUTH_SOCK`, clé SSH ou mot de passe en mémoire session, déconnexion clavier `x`), vérification stricte `~/.ssh/known_hosts` (empreinte `SHA-256`), `chmod` distant, navigation asynchrone avec cache et transferts local ↔ distant.
  - **Mode Diff (`d`) & Diff ligne-à-ligne (`v`)** : comparaison visuelle entre les deux panneaux (`+`, `>`, `<`, `≠`) et diff unifié scrollable entre deux fichiers.
  - **Analyseur d'espace disque (`u`)** : scan récursif avec barres de pourcentage.
  - **Intégration Git (`Alt+G`)** : branche courante dans le breadcrumb, statuts `M` / `A` / `?` / `D` / `R`, bouton `⎇ Git Init`, et panneau Git interactif (`stage`/`unstage`, `commit`, `pull`/`push`, `diff`, `checkout`/création de branche).
  - **Synchronisation différentielle (`Ctrl+Shift+S`)** : comparaison Local ↔ SFTP (ou Local ↔ Local) par taille et horodatage avec prévisualisation avant transfert.
  - **Ligne de commande rapide (`:`)** : exécution de commandes PowerShell dans le répertoire actif.
  - **Configurateur de thème (`t`)** : 14 thèmes intégrés + personnalisation hexadécimale des 14 couleurs (`theme.json`).

## Raccourcis principaux

### Navigation, fichiers & outils

| Raccourci | Action |
|---|---|
| `↑/↓`, `j/k` | Naviguer dans la liste |
| `Entrée` / `Dbl-clic` | Ouvrir dossier, archive ou fichier |
| `Backspace` / `←` | Dossier parent |
| `Alt+←` / `Alt+→` | Historique Précédent / Suivant |
| `Tab` | Changer de panneau |
| `Shift+Tab` / `Alt+0` | Focus barre latérale (`↑/↓`, `Entrée`, `x`:Déco SFTP, `e`, `Suppr`, Clic droit Corbeille) |
| `F10` / `m` | Focus barre d'outils (`←/→/↑/↓`, `Entrée`) |
| `Ctrl+T` / `Ctrl+W` | Nouvel onglet / Fermer l'onglet |
| `Ctrl+L` | Aller au chemin (local, `sftp://`, `archive://`) |
| `Espace` / `Ctrl+A` | Sélectionner / Tout sélectionner |
| `Ctrl+C` / `X` / `V` | Copier / Couper / Coller (file d'attente + débit/ETA) |
| `Ctrl+Z` | Annuler la dernière opération fichier (hors éditeur) |
| `Ctrl+Maj+C` | Copier le chemin d'accès |
| `Ctrl+N` / `F6` | Nouveau fichier |
| `F7` | Nouveau dossier |
| `F2` | Renommer (ou renommage en masse) |
| `Suppr` / `Shift+Suppr` | Corbeille / Suppression définitive (avec confirmation) |
| `F4` / `e` | Éditeur de code IDE (local, SFTP & archives) |
| `x` | Exécuter dans un nouveau terminal |
| `/` | Filtrer le dossier courant |
| `Ctrl+F` / `F3` | Recherche récursive (Nom / Contenu) |
| `Alt+Entrée` | Propriétés (taille, SHA-256/512, `v`:Vérif, `z`:Débloquer, `c`:chmod) |
| `s` / `b` (`Ctrl+B`) / `p` / `.` | Split / Barre latérale / Aperçu / Cachés |
| `d` / `v` | Diff Split / Diff fichier-à-fichier |
| `Alt+G` / `Ctrl+Shift+S` | Panneau Git interactif (détection secrets) / Sync Local ↔ SFTP |
| `u` / `:` | Analyseur disque / Commande shell |
| `Ctrl+J` / `Ctrl+\`` | Tiroir terminal persistant (`Ctrl+R`:Hist, `Alt+S`:SSH/PS) |
| `Ctrl+Shift+P` / `F1` | Palette de commandes |
| `Alt+PgUp` / `Alt+PgDn` | Page PDF ou Hex/Strings (`Alt+H`:Hex↔Strings) |
| `F9` / `Échap` | Mode Sélection Texte |
| `Ctrl+G` | Gestionnaire SFTP/SSH (`t`:Tunnels `-L`/`-R`/`-D`, `x`:Déco, `e`:Édit, `d`:Suppr) |
| `t` / `?` / `q` | Thèmes / Aide / Quitter |

### Éditeur de code IDE (`F4` / `e`)

| Raccourci | Action |
|---|---|
| `Ctrl+B` / `Alt+E` | Afficher / Focus explorateur IDE (`Entrée/→`, `←`, `n`, `F7`, `F2`, `Suppr`, Clic droit) |
| `Ctrl+S` | Sauvegarder (alerte conflit SFTP si modifié à distance) |
| `Ctrl+A` / `Shift+Flèches` | Tout sélectionner / Sélection par plage (Double-clic mot, Triple-clic ligne) |
| `Ctrl+←/→` / `Ctrl+Backspace` | Sauter / Supprimer mot par mot (`Ctrl+Shift+←/→` pour sélectionner) |
| `Tab` / `Shift+Tab` | Indenter / Désindenter le bloc sélectionné |
| `Alt+↑` / `Alt+↓` | Déplacer la ligne ou le bloc haut/bas |
| `Ctrl+G` / `Alt+D` | Aller à `ligne[:col]` / Diff avant sauvegarde |
| `Alt+Shift+F` | Formater (`gofmt`, JSON, espaces fin de ligne) |
| `F2` / `Ctrl+Shift+L` | Modifier toutes les occurrences (multi-curseur, `Ctrl+L` depuis `Ctrl+F`) |
| `Ctrl+O` / `Alt+O` | Afficher / Focus panneau Symboles & Variables |
| `Ctrl+Space` | Autocomplétion (`Tab`/`Entrée`:Valider) |
| `Ctrl+F` / `Ctrl+H` | Rechercher / Remplacer (`Alt+C`:Casse, `Alt+R`:Regex) |
| `Ctrl+D` / `Ctrl+K` / `Alt+:` | Dupliquer la ligne / Commenter-décommenter |
| `Ctrl+Z` / `Ctrl+Y` | Annuler / Rétablir |

## Compilation & installation

```powershell
go test ./...
go build -o fileterm.exe .
```

Pour lancer depuis n'importe quel terminal, ajoutez le dossier du binaire au `PATH` (et éventuellement un alias PowerShell `Set-Alias -Name ftm -Value fileterm.exe` dans `$PROFILE`).

## Structure du projet

```text
FileTerm/
├── main.go                       # Point d'entrée Bubble Tea v2
└── internal/
    ├── fs/                       # Système de fichiers, archives, SFTP, recherche, Git, Diff, DiskUsage, progression
    │   ├── archive.go
    │   ├── diff.go
    │   ├── diskusage.go
    │   ├── entry.go
    │   ├── git.go
    │   ├── ops.go
    │   ├── platform_windows.go / platform_unix.go
    │   ├── progress.go
    │   ├── props.go
    │   ├── run.go
    │   ├── search.go
    │   └── sftp.go
    └── ui/                       # Interface, éditeur, thèmes, souris, drag-and-drop, watcher fsnotify
        ├── actions.go
        ├── editor.go
        ├── highlight.go
        ├── model.go
        ├── pane.go
        ├── theme.go
        ├── types.go
        ├── update.go / view.go
        └── watcher.go
```


## Nouveautés récentes

- **Éditeur avancé (`F4` / `e`)** :
  - `Ctrl+A`, `Shift+Flèches`, `Ctrl+Shift+←/→`, glisser-déposer souris, double-clic (mot), triple-clic (ligne).
  - `F2` / `Ctrl+Shift+L` (ou `Ctrl+L` depuis `Ctrl+F`) : édition multi-curseur de toutes les occurrences.
  - `Tab` / `Shift+Tab` (indentation de bloc), `Alt+↑/↓` (déplacement de ligne/bloc), `Ctrl+←/→` / `Ctrl+Backspace`.
  - `Ctrl+G` (aller à `ligne[:col]`), `Alt+D` (diff avant sauvegarde), `Alt+Shift+F` (formatage `gofmt`/JSON/espaces), `Alt+C` / `Alt+R` (casse & regex dans `Ctrl+F`/`Ctrl+H`).
  - Détection de conflit distant SFTP avant écrasement à la sauvegarde.
- **Tunnels SSH (`Ctrl+G` → `t`)** :
  - Création et gestion de tunnels **Locaux (`-L`)**, **Distants (`-R`)** et **Dynamiques SOCKS5 (`-D`)** directement via les connexions SSH actives.
- **Tiroir Terminal (`Ctrl+J` / `Ctrl+` `)** :
  - Historique persistant (`session.json`), recherche incrémentale `Ctrl+R`, et bascule shell SSH distant (`Alt+S`).
- **Aperçu Binaire & Sécurité** :
  - Vue Hexadécimale et extraction `Strings` (`Alt+H`, pagination `Alt+PgUp/Dn`).
  - File de transfert avec débit (`Mo/s`) et ETA.
  - Détection de secrets (clés privées, tokens) avant commit dans la modale Git (`Alt+G`).
