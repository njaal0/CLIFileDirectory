# CLIFileDirectory

[Read this in English](README.md)

En liten terminal-filutforsker skrevet i Go. Naviger i filsystemet med piltastene, se innholdet i filer og mapper direkte, og bli `cd`-et inn i mappen du står i når du avslutter.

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

## Installasjon

Med [Homebrew](https://brew.sh):

```shell
brew install njaal0/tap/navcd
navcd
```

Første gang spør `navcd` om å legge en liten funksjon i shell-configen din (zsh, bash eller fish). Trykk Enter for ja. Funksjonen trengs fordi et program ikke kan bytte mappe i terminalen det ble startet fra. Når du avslutter med `q` første gang, åpnes et nytt shell i mappen du valgte. Etter det bytter `navcd` mappe direkte.

### Uten Homebrew

```shell
curl -fsSL https://raw.githubusercontent.com/njaal0/CLIFileDirectory/main/install.sh | sh
```

Skriptet laster ned et ferdig program til `~/.local/bin`, kontrollerer det mot sjekksummen og legger funksjonen i shell-configen din. Åpne en ny terminal etterpå, og kjør `navcd`. Finnes det ikke et ferdig program for maskinen din, bygges det fra kildekoden. Det krever Go **1.24+**.

Du kan også bygge fra en klone av repoet med `./install.sh` (krever Go).

### Avinstallere

```shell
navcd --uninstall      # fjerner funksjonen fra shell-configen
brew uninstall navcd   # hvis du brukte Homebrew
```

Brukte du ikke Homebrew, sletter du `~/.local/bin/navcd`, eller `navcd` i Go sin `bin`-mappe hvis du bygde det selv.

Vil du legge til funksjonen igjen, eller svarte du nei første gang? Kjør `navcd --setup`.

---

## Bruk

```shell
navcd             # start i nåværende mappe
navcd ~/Projects  # start i en annen mappe
navcd proj        # gå rett til et bokmerke eller en nylig brukt mappe
```

`navcd proj` åpner mappen `proj` hvis den finnes der du står. Ellers går den rett til det beste treffet blant bokmerker og nylig brukte mapper. Bruk flere ord for å være mer presis, f.eks. `navcd jobb proj`: alle ordene må finnes i stien, og det siste må være i selve mappenavnet.

Nylig brukte mapper er de du har avsluttet i med `q` eller hoppet til med `navcd <navn>`.

Trykk `?` i programmet for full oversikt.

| Tast | Handling |
|---|---|
| `↑` `↓` / `k` `j` | Flytt markering |
| `→` / `l` / `Enter` | Åpne mappe |
| `←` / `h` / `Backspace` | Gå til foreldremappe |
| `g` / `G`, `PgUp` / `PgDn` | Topp / bunn, side opp / ned |
| `~` | Gå til hjemmemappen |
| `-` / `+` | Tilbake / frem |
| `Tab` | Hopp til et bokmerke eller en nylig brukt mappe (`Ctrl+X` fjerner den fra listen) |
| `b` | Legg til / fjern bokmerke for mappen du står i |
| `/` | Filtrer på navn (`Enter` beholder filteret, `Esc` fjerner det) |
| `F` | Finn filer og mapper i undermapper (se [Søk](#søk)) |
| `T` | Søk etter tekst i filer her og i undermapper |
| `.` | Vis / skjul skjulte filer |
| `s` | Bytt sortering: navn, endret, størrelse |
| `S` | Snu sorteringen |
| `z` | Vis / skjul størrelsen på mapper (se [Mappestørrelser](#mappestørrelser)) |
| `J` / `K` | Rull ned / opp i forhåndsvisningen (eller `Shift` + `↓` / `↑`) |
| `Ctrl+R` | Oppdater filer og Git-status |
| `n` / `f` | Ny mappe / ny fil |
| `r` | Gi nytt navn |
| `R` | Gi flere nytt navn i editoren (se [Gi flere nytt navn](#gi-flere-nytt-navn)) |
| `Mellomrom` / `a` | Marker én / alle |
| `c` / `x` | Kopier / klipp ut det som er markert (eller der markøren står) |
| `v` | Lim inn i mappen du står i |
| `d` | Flytt til papirkurven (spør først, og viser hvor mye som ligger i mapper) |
| `u` | Angre flytting, nytt navn eller sletting (spør først) |
| `Esc` | Stopp det som pågår, f.eks. kopiering. Ellers fjern markering eller filter, stopp summering av mapper eller fjern utklipp |
| `e` | Rediger filen i terminalen (se [Editor](#editor)) |
| `o` / `Enter` på fil | Åpne med standardprogram |
| `y` | Kopier stien til utklippstavlen |
| `q` | Avslutt og `cd` inn i mappen |
| `Ctrl+C` | Avslutt uten å bytte mappe |

Sortering, også om den er snudd, og visning av skjulte filer huskes til neste gang.

Listen oppdateres når du kommer tilbake til terminalvinduet, hvis terminalen støtter det. Ellers bruker du `Ctrl+R`. Bruker en disk lang tid på å svare, kan du slutte å vente med `Esc`. Er du i gang med å opprette noe eller gi det nytt navn, blir det likevel gjort ferdig i bakgrunnen. Sletter du mye på én gang, ser du hvor langt det er kommet, og `Esc` stopper før neste fil eller mappe.

### Søk

`F` finner filer og mapper etter navn, og `T` finner tekst inni filer. Begge søker i mappen du står i og alt under den.

- **Store og små bokstaver:** `T` skiller bare mellom dem hvis du skriver en stor bokstav.
- **Treff:** `Enter` går til filen. Etter et søk med `T` står forhåndsvisningen på riktig linje, men den viser bare starten av svært lange filer. `T` viser høyst 20 linjer per fil og 5000 til sammen.
- **Filer `T` hopper over:** binærfiler, filer over 10 MB og, på Mac, filer som bare ligger i iCloud.
- **Utelatt:** Skjulte filer og det Git ignorerer, blir ikke med. Vis skjulte filer med `.` for å ta med begge deler. Innholdet i noen mapper, som `.git` og `node_modules`, blir bare søkt i hvis du starter inni dem.

### Mappestørrelser

`z` summerer mappene der du står, i bakgrunnen. `…` betyr at en mappe ikke er ferdig, `+` at noe i den ikke kunne leses eller er utelatt, og `–` at hele mappen er utelatt (f.eks. `~/Library` på Mac).

Sorterer du etter størrelse, sorteres mappene etter navn til alle er summert. `Esc` stopper, `z` fortsetter, og `Ctrl+R` summerer på nytt. Går du til en annen mappe, skjules størrelsene igjen.

### Git-status

I et Git-repo vises endringer ved siden av filnavnet: `M` endret, `A` lagt til, `?` ny og `!` konflikt. En mappe viser den viktigste endringen i den.

Et repo kan ha innstillinger som får Git til å kjøre programmer. Slike programmer startes aldri når du blar i mapper. Statusen vises derfor ikke for repoer som definerer egne filtre (f.eks. `git lfs install --local`), eller for delvise kloner (`git clone --filter`). Vanlig `git lfs install` fungerer som normalt.

I repoer der statusen ikke vises av disse grunnene, tar `F` og `T` også med det Git ignorerer. Er hjemmemappen din et repo, utelates heller ikke noe på grunn av det når du søker fra selve hjemmemappen.

### Editor

`e` åpner filen i editoren fra `$VISUAL` eller `$EDITOR`. Er ingen av dem satt, brukes `nano`, eller `vi` hvis `nano` ikke finnes. Når du lukker editoren, er du tilbake i appen. `R` bruker den samme editoren.

Vil du bruke en annen editor, legger du f.eks. dette i `~/.zshrc`:

```shell
export EDITOR="code --wait"   # VS Code
```

Med `--wait` venter `navcd` til du lukker filen i VS Code.

### Farger

Appen tilpasser seg lys eller mørk bakgrunn. Blir det feil, f.eks. i `tmux`, kan du velge selv i shell-configen din. Dette er for zsh og bash:

```shell
export NAVCD_THEME=light   # eller dark
```

### Mac

Filer på andre disker enn Mac-ens egen, f.eks. minnepinner, kan ikke slettes fra appen. De blir liggende, og du får en feilmelding.

### Linux

- **Papirkurv:** Appen følger [FreeDesktop-standarden](https://specifications.freedesktop.org/trash/latest), så du kan gjenopprette filer fra filbehandleren eller med f.eks. `trash-cli`. Filer på andre disker havner i en papirkurv på sin egen disk. Går ikke det, f.eks. fordi du ikke har skrivetilgang øverst på disken, blir filen liggende, og du får en feilmelding. På minnepinner med FAT eller exFAT kan det hende du ikke får angret hvis pinnen har vært koblet fra i mellomtiden. Filen ligger da fortsatt i papirkurven på pinnen.
- **Utklippstavle:** For `y` bør du ha `wl-clipboard` (Wayland), eller `xclip` eller `xsel` (X11). Ellers, og over SSH, ber appen terminalen om å kopiere. Ikke alle terminaler støtter det.
- **Åpne filer:** `o` bruker `xdg-open`, som ligger i pakken `xdg-utils`.

### Kopiere og flytte

Marker det du vil ha med, trykk `c` eller `x`, gå til en annen mappe og trykk `v`. Uten markering gjelder det filen eller mappen markøren står på.

- **Ingenting overskrives.** Er navnet opptatt, får den nye filen et nummer, f.eks. `notat 2.txt`.
- **Kopieringen skjer i bakgrunnen.** Du ser størrelse og prosent, og kan bla videre imens. `Esc` stopper og fjerner det som er halvferdig, mens det som allerede er ferdig, blir værende.
- **Flytting mellom disker:** Originalen slettes først når alt i filen eller mappen er kopiert, og bare hvis den ikke er endret underveis.
- **Plass på disken:** Det som helt klart ikke får plass, blir ikke kopiert. På noen disker, som Mac-ens egen (APFS) og btrfs eller ZFS, kan ikke appen vite det på forhånd. Da prøver den.

### Gi flere nytt navn

`R` åpner navnene på det som er markert, i editoren din, med ett navn per linje. Er ingenting markert, gjelder det alt i listen. Endre navnene, lagre og lukk. Behold rekkefølgen og antallet linjer.

Appen spør før den gir nye navn, og to filer kan godt bytte navn med hverandre. Er det noe galt med navnene, ser du hva, og `e` åpner dem igjen så du kan rette dem. `u` angrer alt på én gang.

### Angre

`u` angrer den siste flyttingen, navneendringen eller slettingen til papirkurven. Trykk flere ganger for å gå lenger tilbake. Appen viser hva som skal angres, og spør først.

- **Ingenting overskrives.** Er den opprinnelige plassen opptatt, blir filen liggende der den er, så du kan rydde plass og prøve igjen. Hvis noe ikke kan angres, kan du hoppe over det med `s`.
- **Det må være den samme filen.** Har noe annet tatt plassen dens, blir det ikke flyttet. Det gjelder også hvis et annet program har lagret filen på nytt ved å bytte den ut. Du kan fortsatt angre hvis du redigerte den med `e` og editoren var åpen til du var ferdig.
- **Kopier og nye filer** kan ikke angres med `u`. Slett dem med `d` i stedet.
- **Du kan bare angre til du lukker appen.** Etter det må slettede filer hentes fra papirkurven.

---

## Utvikling

```shell
make test   # kjør tester
make build  # bygg til ./bin/navcd
```

CI kjører også `test/e2e.py`. Det installerer en ferdig pakke med `install.sh` og prøver appen i ekte terminaler.

Se [RELEASING.md](RELEASING.md) for hvordan du lager en ny versjon.

## Lisens

[MIT](LICENSE)
