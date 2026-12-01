# Lage en ny versjon

## Hver gang

Sjekk at testene på `main` er grønne på GitHub, og lag en tag:

```shell
git switch main && git pull
git tag v1.0.0
git push origin v1.0.0
```

GitHub kjører testene på nytt og lager en release med ferdige programmer for macOS og Linux. Det er disse `install.sh` laster ned. Er Homebrew satt opp (se under), oppdateres det også.

Bruk f.eks. `v1.0.0-rc1` for en prøveversjon. Da oppdateres ikke Homebrew, og `install.sh` fortsetter å bruke siste vanlige versjon.

### Hvis macOS-jobben ikke starter

Noen ganger har ikke GitHub en ledig Mac. Da avbrytes jobben etter en stund med meldingen «The job was not acquired by Runner». Det er ikke en feil i koden. Åpne kjøringen, og velg **Re-run jobs → Re-run failed jobs**. Er `release`-jobben allerede ferdig, må den ikke kjøres på nytt.

## Sette opp Homebrew (én gang)

1. Lag et offentlig repo som heter `homebrew-tap`, og huk av for å legge til en README. Repoet kan ikke være tomt.
2. Lag et [fine-grained token](https://github.com/settings/personal-access-tokens/new) som **bare** har tilgang til `homebrew-tap`, med **Contents: Read and write**.
3. Lagre tokenet i **`CLIFileDirectory`**, ikke i `homebrew-tap`. Det er herfra oppdateringen av Homebrew kjøres:
   1. Åpne [Actions secrets for `CLIFileDirectory`](https://github.com/njaal0/CLIFileDirectory/settings/secrets/actions), og trykk **New repository secret**.
   2. Skriv `HOMEBREW_TAP_TOKEN` under **Name**, og lim inn selve tokenet under **Secret**.
   3. Trykk **Add secret**. Når tokenet utløper, lager du et nytt og oppdaterer hemmeligheten.
4. Lag en vanlig versjon, f.eks. `v0.1.0`. Prøveversjoner som `v0.1.0-rc1` oppdaterer ikke Homebrew. Vent til jobben `homebrew` er ferdig og `Formula/navcd.rb` ligger i `homebrew-tap`. Test så:

   ```shell
   brew update
   brew install njaal0/tap/navcd
   navcd
   ```

Homebrew bygger programmet fra kildekoden og installerer Go selv når det trengs. Ferdige programmer måtte ha vært signert hos Apple for å kunne installeres på Mac med Homebrew uten å omgå sikkerhetssjekken i macOS.

Formelen lages av `packaging/formula.sh`. Gjør endringer der og ikke i `homebrew-tap`, siden filen der overskrives for hver nye versjon.
