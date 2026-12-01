# Telegram Safe Control

Apne hi Windows PC ke liye ek visible Telegram status bot.
PC par sirf exe run karna hai; window band karte hi bot band ho jata hai.
Isme PC control ka koi action nahi hai — sirf status milta hai.

## Features

Connect hone ke baad Telegram par sirf tumhari chat se ye 3 commands chalenge:

- `/status` - PC online hai ya nahi, PC name, time, uptime, RAM aur battery
- `/ping` - bot alive hai ya nahi
- `/help` - commands ki list

Har command PC ki window me aur `control.log` file me log hota hai.

## Tg bot ke liye kya kya chahiye

1. Telegram me `@BotFather` se apna bot banao aur uska token lo. Token kisi ke saath share mat karo, chat me mat bhejo.
2. Windows PC par internet hona chahiye.

Chat ID ya pairing code manually daalne ki zaroorat nahi hai. Config file kholne ki bhi zaroorat nahi hai.

## Setup

1. Installer chalao.
2. `TelegramSafeControl.exe` chalao. Sirf pehli baar window me BotFather wala token paste karke Enter dabao; token PC par apne aap save ho jayega.
3. Telegram par apne bot ko `/start` bhejo. Tumhari chat apne aap connect ho jayegi. Telegram ka rule hai ki bot pehle message nahi bhej sakta, isliye ek baar `/start` bhejna zaroori hai.
4. Ab `/help` bhej kar commands dekho.

Uske baad har baar PC par sirf exe run karna hai, aur kuch nahi.

Band karne ke liye PC par window close karo ya Ctrl+C dabao. Dobara connect karna ho to `config.json` me `authorized_chat_id` ko `0` karke exe dobara chalao aur 10 minute ke andar `/start` bhejo. Token badalna ho to `config.json` delete karke exe dobara chalao; window me naya token paste karne ko bolega.

## Safety notes

- Sirf apne PC par chalao.
- Token exe ke andar nahi hota; pehli baar paste karne par sirf tumhare PC ki `config.json` me save hota hai. Token kabhi chat me mat bhejo; galti se bhej diya ho to BotFather se `/revoke` karke naya token banao.
- App auto-start nahi hota; har baar tumhe khud chalana padega.
- Connect hone ke baad sirf tumhari chat ke commands obey hote hain; baaki sab ignore hote hain.
- Auto-connect sirf exe start hone ke 10 minute ke andar hota hai, taaki baad me koi aur chat connect na ho jaye.

## Build (GitHub Actions)

Repo me push karne par `.github/workflows/build.yml` Windows runner par:

1. Go se `TelegramSafeControl.exe` build karta hai
2. Inno Setup se `TelegramSafeControl-Setup.exe` installer banata hai
3. Dono files ko workflow artifact ke roop me upload karta hai
4. `v*` tag push karne par GitHub Release me bhi attach karta hai

Local build ke liye Windows par Go install karke `build.bat` chalao.
