# CLIFileDirectory

En liten terminal-filutforsker skrevet i Go. Naviger i filsystemet med piltastene, se innholdet i filer og mapper direkte, og bli `cd`-et inn i mappen du står i når du avslutter.

```
 📁 ~/Desktop/Go/CLIFileDirectory               2 folders · 3 files · 3 hidden  sort: name
──────────────────────────────────────────────┬────────────────────────────────────────────
  cmd/                          Nov 27 19:40  │ internal/
▶ internal/                     Nov 27 19:43  │ 5 items
  go.mod                1.1 KB  Nov 27 19:43  │
  go.sum                4.0 KB  Sep 18  2025  │ fs/
  README.md             1.1 KB  Jan  8 14:33  │ shell/
──────────────────────────────────────────────┴────────────────────────────────────────────
 2/5  drwxr-xr-x  Nov 27 19:43
 ↑↓ move   → open   ← up   / search   n folder   f file   r rename   ? help   q cd & quit
```

---

## Installasjon

Krever Go **1.24+**.

Fra en klone av repoet:

```shell
./install.sh        # eller: make install
```

Uten å klone:

```shell
curl -fsSL https://raw.githubusercontent.com/njaal0/CLIFileDirectory/main/install.sh | sh
```

Åpne en ny terminal, og kjør:

```shell
navcd
```

Installasjonen bygger `filenav` og legger `navcd`-kommandoen inn i shell-configen din (`~/.zshrc`, `~/.bashrc`/`~/.bash_profile`, eller fish), så du slipper å redigere den selv. Shell oppdages automatisk; overstyr med f.eks. `./install.sh bash`.

Kjøres installasjonen på nytt, oppdateres den eksisterende blokken i stedet for å legge til en ny.

**Avinstallere:** `filenav uninstall` (fjerner kun blokken installasjonen la til).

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
| `F` | Søk i undermapper |
| `.` | Vis / skjul skjulte filer |
| `s` | Bytt sortering: navn, endret, størrelse |
| `n` / `f` | Ny mappe / ny fil |
| `r` | Gi nytt navn |
| `Mellomrom` / `a` | Marker én / alle |
| `c` / `x` | Kopier / klipp ut det som er markert (eller der markøren står) |
| `v` | Lim inn i mappen du står i |
| `d` | Flytt til papirkurven (spør først) |
| `Esc` | Stopp kopiering, ellers fjern markering, filter eller utklipp |
| `o` / `Enter` på fil | Åpne med standardprogram |
| `y` | Kopier stien til utklippstavlen |
| `q` | Avslutt og `cd` inn i mappen |
| `Ctrl+C` | Avslutt uten å bytte mappe |

### Kopiere og flytte

Marker det du vil ha med, trykk `c` eller `x`, gå til en annen mappe og trykk `v`. Uten markering gjelder det filen eller mappen markøren står på.

- **Ingenting overskrives.** Er navnet opptatt, får den nye filen et nummer, f.eks. `notat 2.txt`.
- **Kopieringen skjer i bakgrunnen.** Du kan bla videre imens. `Esc` stopper og fjerner det som er halvferdig, mens det som allerede er ferdig, blir værende.
- **Flytting mellom disker:** Originalen slettes først når alt i filen eller mappen er kopiert, og bare hvis den ikke er endret underveis.

---

## Utvikling

```shell
make test   # kjør tester
make build  # bygg til ./bin/filenav
```
