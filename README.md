# FileTerm

Explorateur de fichiers TUI en Go ([Bubble Tea v2](https://charm.land/bubbletea/v2) + [Lip Gloss v2](https://charm.land/lipgloss/v2)) avec support complet souris, glisser-déposer, double panneau, archives virtuelles, SFTP/tunnels SSH, Git interactif, terminal intégré et éditeur de code.

## Fonctionnalités

- **Panneaux & Navigation** : double panneau (`s`), onglets (`Ctrl+T`/`Ctrl+W`), redimensionnement souris/clavier, barre latérale (Accès rapide, lecteurs, Favoris, SFTP/SSH), glisser-déposer (déplacement local, copie vers/depuis SFTP), menus contextuels.
- **Fichiers & Archives** : copier/couper/coller avec progression, débit et Undo (`Ctrl+Z`), renommage simple/masse (`F2`), corbeille/suppression avec confirmation, propriétés (`Alt+Entrée` : taille, `SHA-256`/`SHA-512`, `Zone.Identifier`, EXIF, `chmod`), navigation et édition directe dans `.zip`/`.tar`/`.tar.gz` (`archive://`).
- **Aperçu (`p`)** : Sixel haute résolution (images, PDF multipage), `.docx`/`.doc`, tableaux `.xlsx`/`.csv`/`.tsv`, EXIF/RAW, coloration syntaxique, vue Hex/Strings (`Alt+H`).
- **Éditeur IDE (`F4`/`e`)** : édition locale, SFTP et intra-archive, explorateur intégré (`Ctrl+B`), panneau Symboles (`Ctrl+O`), autocomplétion (`Ctrl+Space`), multi-curseur (`F2`/`Ctrl+Shift+L`), recherche/remplacement regex (`Ctrl+F`/`Ctrl+H`), diff avant sauvegarde (`Alt+D`), formatage (`Alt+Shift+F`), sélection d'encodage (`F8` : UTF-8, UTF-8 BOM, UTF-16 LE/BE, Windows-1252) et préservation `LF`/`CRLF`.
- **SFTP & Tunnels SSH (`Ctrl+G`)** : profils persistants, agent SSH, vérification `known_hosts`, tunnels locaux (`-L`), distants (`-R`) et SOCKS5 (`-D`), synchronisation différentielle (`Ctrl+Shift+S`).
- **Git & Outils** : branche et statuts dans les panneaux, Git interactif (`Alt+G` : stage/commit/pull/push/branches + détection de secrets), tiroir terminal PowerShell/SSH (`Ctrl+J`), recherche récursive (`Ctrl+F`), analyseur disque (`u`), palette (`Ctrl+Shift+P`/`F1`), 14 thèmes (`t`).

## Raccourcis principaux

### Panneaux & outils

| Raccourci | Action |
|---|---|
| `↑/↓`, `Entrée`, `←` | Naviguer, ouvrir (dossier/archive/fichier), dossier parent |
| `Alt+←` / `Alt+→` | Historique Précédent / Suivant |
| `Tab` / `Shift+Tab` | Changer de panneau / Focus barre latérale |
| `Ctrl+T` / `Ctrl+W` / `Ctrl+L` | Nouvel onglet / Fermer / Aller au chemin |
| `Espace` / `Ctrl+A` | Sélectionner / Tout sélectionner |
| `Ctrl+C` / `X` / `V` / `Z` | Copier / Couper / Coller / Annuler |
| `Ctrl+N` / `F7` / `F2` / `Suppr` | Nouveau fichier / Dossier / Renommer / Supprimer |
| `F4` / `e` | Éditeur de code IDE |
| `/` / `Ctrl+F` | Filtrer le dossier / Recherche récursive (Nom/Contenu) |
| `Alt+Entrée` / `p` / `s` / `b` / `.` | Propriétés / Aperçu / Split / Barre latérale / Cachés |
| `d` / `v` / `u` / `x` | Diff Split / Diff fichiers / Espace disque / Exécuter |
| `Ctrl+G` / `Alt+G` / `Ctrl+Shift+S` | SFTP & Tunnels / Git interactif / Sync Local ↔ SFTP |
| `Ctrl+J` / `:` | Tiroir terminal / Commande rapide |
| `Ctrl+Shift+P` / `t` / `F9` / `?` / `q` | Palette / Thèmes / Sélection texte / Aide / Quitter |

### Éditeur de code (`F4` / `e`)

| Raccourci | Action |
|---|---|
| `Ctrl+B` / `Alt+E` | Afficher / Focus explorateur IDE (`n`, `F7`, `F2`, `Suppr`, `g`:Git Init) |
| `Ctrl+O` / `Alt+O` / `Ctrl+Space` | Panneau Symboles / Autocomplétion |
| `Ctrl+S` / `Alt+A` / `F8` / `Alt+L` | Sauvegarder / Mode ^S↔Focus / Encodage / `LF`↔`CRLF` |
| `Ctrl+T` / `Ctrl+W` / `Alt+←/→` | Nouvel onglet (max 7) / Fermer / Changer d'onglet |
| `Alt+Z` / `Alt+Shift+Z` / `Alt+I` | Word Wrap / Limite wrap / Caractères invisibles |
| `Alt+T` / `Ctrl+]` (`Alt+M`) | Indentation (`2`/`4`/`Tab`) / Saut à la paire `()[]{}` |
| `Ctrl+D` / `Alt+K` / `Ctrl+K` | Dupliquer / Supprimer / Commenter la ligne |
| `Ctrl+F` / `Ctrl+H` / `F2` / `Alt+J` | Rechercher / Remplacer / Toutes occurrences / Occurrence suivante |
| `Alt+Shift+S` / `Alt+U` | Trier les lignes / Trier et dédoublonner |
| `Ctrl+G` / `Alt+D` / `Alt+Shift+F` | Aller à `ligne[:col]` / Diff / Formater |
| `Alt+↑/↓` / `Tab` / `Shift+Tab` | Déplacer ligne ou bloc / Indenter ou désindenter |
| `Ctrl+Z` / `Ctrl+Y` | Annuler / Rétablir |

## Compilation & tests

```powershell
go vet ./...
go test ./...
go build -o fileterm.exe .
```

## Architecture

- `main.go` : point d'entrée Bubble Tea v2.
- `internal/fs/` : opérations fichiers, encodages, archives VFS, SFTP/tunnels SSH, Git, Diff, Sync, EXIF, recherche, secrets, analyse disque.
- `internal/ui/` : interface TUI, éditeur de code, coloration syntaxique, aperçus Sixel/PDF/Office, tiroir terminal, thèmes, souris/glisser-déposer, watcher `fsnotify`.
