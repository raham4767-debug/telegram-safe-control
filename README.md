# Telegram Safe Control

Ek Telegram bot, multiple PC. Har PC par sirf exe run karna hai — exe me
koi token, chat ID ya pairing code nahi hai. Bot token sirf relay server
par hota hai; PCs relay se connect hote hain aur sirf status bhejte hain.
Koi PC control action, screenshot, keylog ya file access nahi hai.

## Features

Telegram par sirf owner chat se ye commands chalenge:

- `/pcs` - PC list; offline PC ka last seen time bhi dikhta hai
- `/status` - sab PC ka status (PC name/nickname, time, uptime, RAM, CPU, disk, battery)
- `/status <pc-name>` - ek PC ka status
- `/nick <pc-name> <nickname>` - PC ka nickname set karo
- `/revoke <pc-name>` - device revoke karo; PC nayi key se dobara pair ho jayega
- `/ping` - bot/relay alive hai ya nahi
- `/help` - commands ki list

Battery 20% ya usse kam ho aur charger na laga ho to bot owner chat me low-battery alert bhejta hai.

Har PC par window visible rehti hai; window band karte hi wo PC disconnect ho jata hai. Har action PC ki window me aur `control.log` me log hota hai.

## Setup (ek baar)

### 1. Bot banao

Telegram me `@BotFather` se bot banao aur token lo. Token chat me mat bhejo aur exe me mat daalo; token sirf relay server par lagega. Galti se token chat me bhej diya ho to BotFather se `/revoke` karke naya token banao.

### 2. Relay server deploy karo (Railway)

1. Railway par is repo se service deploy karo: build command `go build -o relay ./server`, start command `./relay`.
2. Railway service ke Variables me `BOT_TOKEN` naam ka variable add karke naya bot token daalo, aur `DEVICE_SECRET` naam ka variable add karke ek lamba random secret daalo. Wahi same `DEVICE_SECRET` value GitHub Actions Secrets me bhi honi chahiye (step 3). Secret ki value chat ya repo me kabhi mat daalo.
3. Deploy ke baad relay ka URL milega. `/healthz` kholne par `ok` aana chahiye. Relay server koi log nahi likhta.

### 3. Relay URL exe me daalo

GitHub repo ke Settings → Secrets and variables → Actions → Variables me `RELAY_URL` naam ka variable add karke relay URL daalo, aur Secrets me `DEVICE_SECRET` naam ka secret add karke wahi value daalo jo Railway Variables me hai. Phir workflow dobara chalao. Naya installer exe me relay URL pehle se hoga, aur exe build ke time secret ke saath relay se authenticate karega. Relay URL secret nahi hai; token aur secret ki value kabhi repo ya chat me mat daalo. Relay par `DEVICE_SECRET` tab set karo jab naya release live ho jaye, taaki purane PC update se pehle disconnect na hon.

### 4. Har PC par sirf exe run karo

1. Installer chalao; setup ke baad exe automatic chal jayega aur PC relay se connect ho jayega. Shortcut nahi banta, aur PC login par app auto-start hoga.
2. Telegram par bot ko ek baar `/start` bhejo (bot pehle message nahi bhej sakta). Pehla `/start` tumhari chat ko owner bana deta hai.
3. `/pcs` aur `/status` bhej kar sab PC dekho.

Relay URL badalna ho to PC par `config.json` delete karke exe dobara chalao; window me naya relay URL paste karne ko bolega.

## Safety notes

- Token sirf relay server ke environment me rehta hai; exe, repo aur installer me token nahi hota.
- Sirf owner chat ke commands obey hote hain; baaki sab ignore hote hain.
- Har PC ki apni unique device key hoti hai. Registration par server key ka proof verify karta hai; galat secret ya galat key wala connection reject ho jata hai, aur kisi existing DeviceID ko spoof karke purana connection nahi hataya ja sakta. Secret aur private key kabhi log me nahi likhe jate.
- WebSocket par sirf allowed origins accept hote hain; browser se aane wale unknown origins reject ho jate hain. Origin check device authentication ke saath lagta hai, uska replacement nahi hai.
- Device messages par size limit, type aur request ID validation, read deadline aur rate limit lage hain; oversized ya invalid messages reject ho jate hain.
- PCs sirf status bhejte hain; relay se PC par koi control action nahi jata.
- Setup ke baad app automatic chalta hai aur PC login par auto-start hota hai. Uninstall karne par (Windows Settings > Apps se) app ki saari files aur auto-start dono hat jate hain. Naya version aane par app relay se naya Setup download karke SHA256 verify karta hai aur khud silent install kar leta hai; manual install ki zaroorat nahi hai.

## Build (GitHub Actions)

Repo me push karne par `.github/workflows/build.yml` Windows runner par:

1. Go se `TelegramSafeControl.exe` build karta hai (`RELAY_URL` variable ke saath)
2. Inno Setup se `TelegramSafeControl-Setup.exe` installer banata hai
3. Dono files ko workflow artifact ke roop me upload karta hai
4. `v*` tag push karne par GitHub Release me bhi attach karta hai

Local build ke liye Windows par Go install karke `build.bat` chalao.
