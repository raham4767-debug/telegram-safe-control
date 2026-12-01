# Telegram Safe Control

Ek Telegram bot, multiple PC. Har PC par sirf exe run karna hai — exe me
koi token, chat ID ya pairing code nahi hai. Bot token sirf relay server
par hota hai; PCs relay se connect hote hain aur sirf status bhejte hain.
Koi PC control action, screenshot, keylog ya file access nahi hai.

## Features

Telegram par sirf owner chat se ye commands chalenge:

- `/pcs` - connected PC list
- `/status` - sab PC ka status (PC name, time, uptime, RAM, battery)
- `/status <pc-name>` - ek PC ka status
- `/ping` - bot/relay alive hai ya nahi
- `/help` - commands ki list

Har PC par window visible rehti hai; window band karte hi wo PC disconnect ho jata hai. Har action PC ki window me aur `control.log` me log hota hai.

## Setup (ek baar)

### 1. Bot banao

Telegram me `@BotFather` se bot banao aur token lo. Token chat me mat bhejo aur exe me mat daalo; token sirf relay server par lagega. Galti se token chat me bhej diya ho to BotFather se `/revoke` karke naya token banao.

### 2. Relay server deploy karo (Render)

1. Render par is repo se Blueprint deploy karo (`render.yaml` repo me hai), ya manually Web Service banao: build command `go build -o relay ./server`, start command `./relay`.
2. Render service ke Environment me `BOT_TOKEN` naam ka variable add karke naya bot token daalo.
3. Deploy ke baad relay ka URL milega, jaise `https://telegram-safe-control-relay.onrender.com`. `/healthz` kholne par `ok` aana chahiye.

### 3. Relay URL exe me daalo

GitHub repo ke Settings → Secrets and variables → Actions → Variables me `RELAY_URL` naam ka variable add karke relay URL daalo, phir workflow dobara chalao. Naya installer exe me relay URL pehle se hoga. Relay URL secret nahi hai; token kabhi repo ya exe me mat daalo.

### 4. Har PC par sirf exe run karo

1. Installer chalao aur `TelegramSafeControl.exe` run karo. Bas, PC relay se connect ho jayega.
2. Telegram par bot ko ek baar `/start` bhejo (bot pehle message nahi bhej sakta). Pehla `/start` tumhari chat ko owner bana deta hai.
3. `/pcs` aur `/status` bhej kar sab PC dekho.

Relay URL badalna ho to PC par `config.json` delete karke exe dobara chalao; window me naya relay URL paste karne ko bolega.

## Safety notes

- Token sirf relay server ke environment me rehta hai; exe, repo aur installer me token nahi hota.
- Sirf owner chat ke commands obey hote hain; baaki sab ignore hote hain.
- PCs sirf status bhejte hain; relay se PC par koi control action nahi jata.
- App auto-start nahi hota; har baar tumhe khud chalana padega.

## Build (GitHub Actions)

Repo me push karne par `.github/workflows/build.yml` Windows runner par:

1. Go se `TelegramSafeControl.exe` build karta hai (`RELAY_URL` variable ke saath)
2. Inno Setup se `TelegramSafeControl-Setup.exe` installer banata hai
3. Dono files ko workflow artifact ke roop me upload karta hai
4. `v*` tag push karne par GitHub Release me bhi attach karta hai

Local build ke liye Windows par Go install karke `build.bat` chalao.
