# CLIFileDirectory

[Les dette på norsk](README.no.md)

A small terminal file browser written in Go. Move around the filesystem with the arrow keys, see what's in files and folders right away, and get `cd`-ed into the folder you're in when you quit.

```
 📁 ~/Desktop/Go/CLIFileDirectory               2 folders · 3 files · 3 hidden  sort: name
──────────────────────────────────────────────────┬─────────────────────────────────────────
   cmd/                                           │ internal/
▶  internal/                                      │ 3 items
   go.mod                                 1.1 KB  │
   go.sum                                 4.0 KB  │ fs/
   README.md                              1.1 KB  │ shell/
                                                  │ ui/
──────────────────────────────────────────────────┴─────────────────────────────────────────
 2/5  drwxr-xr-x  Nov 27 19:43
 ↑↓ move   → open   ← up   / search   tab jump   F find   ? help   q cd & quit
```

---

## Installation

With [Homebrew](https://brew.sh):

```shell
brew install njaal0/tap/navcd
navcd
```

The first time, `navcd` asks to add a small function to your shell config (zsh, bash or fish). Press Enter for yes. The function is needed because a program can't change the folder of the terminal it was started from. When you quit with `q` the first time, a new shell opens in the folder you chose. After that, `navcd` changes folder directly.

### Without Homebrew

```shell
curl -fsSL https://raw.githubusercontent.com/njaal0/CLIFileDirectory/main/install.sh | sh
```

The script downloads a ready-made program to `~/.local/bin`, checks it against its checksum and adds the function to your shell config. Open a new terminal afterwards, and run `navcd`. If there's no ready-made program for your computer, it's built from source. That requires Go **1.24+**.

You can also build from a clone of the repo with `./install.sh` (requires Go).

### Uninstalling

```shell
navcd --uninstall      # removes the function from your shell config
brew uninstall navcd   # if you used Homebrew
```

If you didn't use Homebrew, delete `~/.local/bin/navcd`, or `navcd` in Go's `bin` folder if you built it yourself.

Want to add the function again, or said no the first time? Run `navcd --setup`.

---

## Usage

```shell
navcd             # start in the current folder
navcd ~/Projects  # start in another folder
navcd proj        # go straight to a bookmark or recent folder
```

`navcd proj` opens the folder `proj` if there is one where you are. Otherwise it goes straight to the best match among your bookmarks and recent folders. Use more words to be more precise, e.g. `navcd work proj`: all the words must be in the path, and the last one must be in the folder's own name.

Recent folders are those you've quit in with `q` or jumped to with `navcd <name>`.

Press `?` in the app for all the keys.

| Key | Action |
|---|---|
| `↑` `↓` / `k` `j` | Move selection |
| `→` / `l` / `Enter` | Open folder |
| `←` / `h` / `Backspace` | Go to parent folder |
| `g` / `G`, `PgUp` / `PgDn` | Top / bottom, page up / down |
| `~` | Go to home folder |
| `-` / `+` | Back / forward |
| `Tab` | Jump to a bookmark or recent folder (`Ctrl+X` removes it from the list) |
| `b` | Add / remove a bookmark for the folder you're in |
| `/` | Filter by name (`Enter` keeps the filter, `Esc` clears it) |
| `F` | Find files and folders in subfolders (see [Searching](#searching)) |
| `T` | Search for text in files here and in subfolders |
| `.` | Show / hide hidden files |
| `s` | Cycle sort: name, modified, size |
| `S` | Reverse the sort order |
| `z` | Show / hide folder sizes (see [Folder sizes](#folder-sizes)) |
| `J` / `K` | Scroll the preview down / up (or `Shift` + `↓` / `↑`) |
| `Ctrl+R` | Refresh files and Git status |
| `n` / `f` | New folder / new file |
| `r` | Rename |
| `R` | Rename several in your editor (see [Renaming several](#renaming-several)) |
| `Space` / `a` | Select one / all |
| `c` / `x` | Copy / cut what's selected (or the item under the cursor) |
| `v` | Paste into the folder you're in |
| `d` | Move to Trash (asks first, and shows how much is inside folders) |
| `u` | Undo a move, rename or deletion (asks first) |
| `Esc` | Stop what's in progress, such as copying. Otherwise unselect or clear the filter, stop adding up folders or clear the clipboard |
| `e` | Edit the file in the terminal (see [Editor](#editor)) |
| `o` / `Enter` on a file | Open with default app |
| `y` | Copy the path to the clipboard |
| `q` | Quit and `cd` into the folder |
| `Ctrl+C` | Quit without changing folder |

The sort order, reversed or not, and whether hidden files are shown are remembered until next time.

The list is refreshed when you come back to the terminal window, if the terminal supports it. Otherwise, use `Ctrl+R`. If a disk takes a long time to respond, you can stop waiting with `Esc`. If you're creating or renaming something, that still finishes in the background. When you delete a lot at once, you can see how far it has come, and `Esc` stops before the next item.

### Searching

`F` finds files and folders by name, and `T` finds text inside files. Both search the folder you're in and everything below it.

- **Upper and lower case:** `T` ignores case unless you type an upper-case letter.
- **Matches:** `Enter` goes to the file. After a search with `T`, the preview is at the right line, but it only shows the start of very long files. `T` shows at most 20 lines per file and 5,000 in total.
- **Files that `T` skips:** binary files, files over 10 MB and, on a Mac, files that are only in iCloud.
- **Left out:** Hidden files and what Git ignores aren't included. Show hidden files with `.` to include both. What's inside some folders, such as `.git` and `node_modules`, is only searched if you start inside them.

### Folder sizes

`z` adds up the folders where you are, in the background. `…` means that a folder isn't done, `+` that something in it couldn't be read or was left out, and `–` that the whole folder was left out (e.g. `~/Library` on a Mac).

When you sort by size, folders are sorted by name until they've all been added up. `Esc` stops, `z` continues, and `Ctrl+R` counts again. If you go to another folder, the sizes are hidden again.

### Git status

In a Git repo, changes are shown next to the file name: `M` modified, `A` added, `?` new and `!` conflict. A folder shows the most important change inside it.

A repo can have settings that make Git run programs. Such programs are never started when you browse folders. The status is therefore not shown for repos that define their own filters (e.g. `git lfs install --local`), or for partial clones (`git clone --filter`). A normal `git lfs install` works as usual.

In repos where the status isn't shown for these reasons, `F` and `T` include what Git ignores as well. If your home folder is a repo, nothing is left out because of that either when you search from the home folder itself.

### Editor

`e` opens the file in the editor from `$VISUAL` or `$EDITOR`. If neither is set, `nano` is used, or `vi` if there's no `nano`. When you close the editor, you're back in the app. `R` uses the same editor.

To use another editor, add e.g. this to `~/.zshrc`:

```shell
export EDITOR="code --wait"   # VS Code
```

With `--wait`, `navcd` waits until you close the file in VS Code.

### Colors

The app adapts to a light or dark background. If it gets it wrong, e.g. in `tmux`, you can choose for yourself in your shell config. This is for zsh and bash:

```shell
export NAVCD_THEME=light   # or dark
```

### Mac

Files on other disks than your Mac's own, such as USB sticks, can't be deleted from the app. They're left alone, and you get an error message.

### Linux

- **Trash:** The app follows the [FreeDesktop standard](https://specifications.freedesktop.org/trash/latest), so you can restore files from your file manager or with e.g. `trash-cli`. Files on other disks go to a trash on their own disk. If that isn't possible, e.g. because you don't have write access at the top of the disk, the file is left alone and you get an error message. On USB sticks with FAT or exFAT, undo may be refused if the stick has been unplugged in the meantime. The file is then still in the stick's trash.
- **Clipboard:** For `y` you should have `wl-clipboard` (Wayland), or `xclip` or `xsel` (X11). Otherwise, and over SSH, the app asks the terminal to copy. Not all terminals support that.
- **Opening files:** `o` uses `xdg-open`, which is in the package `xdg-utils`.

### Copying and moving

Select what you want to include, press `c` or `x`, go to another folder and press `v`. If nothing is selected, it applies to the file or folder under the cursor.

- **Nothing is overwritten.** If the name is taken, the new file gets a number, e.g. `note 2.txt`.
- **Copying happens in the background.** You can see the size and percentage, and keep browsing in the meantime. `Esc` stops and removes what's incomplete, while what's already done stays.
- **Moving between disks:** The original is only deleted once everything in the file or folder has been copied, and only if it hasn't changed along the way.
- **Disk space:** What clearly doesn't fit isn't copied. On some disks, such as a Mac's own (APFS) and btrfs or ZFS, the app can't know that in advance. Then it tries.

### Renaming several

`R` opens the names of what's selected in your editor, one name per line. If nothing is selected, it applies to everything in the list. Change the names, save and close. Keep the order and the number of lines.

The app asks before it renames anything, and two files can swap names. If something is wrong with the names, you're told what, and `e` opens them again so you can fix them. `u` undoes it all in one step.

### Undo

`u` undoes the last move, rename or deletion to the Trash. Press it several times to go further back. The app shows what will be undone, and asks first.

- **Nothing is overwritten.** If the original place is taken, the file stays where it is, so you can make room and try again. If something can't be undone, you can skip it with `s`.
- **It has to be the same file.** If something else has taken its place, that isn't moved. This also applies if another program has saved the file again by replacing it. You can still undo if you edited it with `e` and the editor was open until you were done.
- **Copies and new files** can't be undone with `u`. Delete them with `d` instead.
- **You can only undo until you close the app.** After that, deleted files have to be restored from the Trash.

---

## Development

```shell
make test   # run the tests
make build  # build to ./bin/navcd
```

CI also runs `test/e2e.py`. It installs a finished package with `install.sh` and tries the app in real terminals.

See [RELEASING.md](RELEASING.md) (in Norwegian) for how to make a new version.

## License

[MIT](LICENSE)
