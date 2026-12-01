# Telegram Safe Control

Apne hi Windows PC ke liye ek visible Telegram status bot.
PC par window khuli rehti hai; window band karte hi bot band ho jata hai.
Isme PC control ka koi action nahi hai — sirf status milta hai.

## Features

Pair hone ke baad Telegram par sirf tumhari chat se ye 3 commands chalenge:

- `/status` - PC online hai ya nahi, PC name, time, uptime, RAM aur battery
- `/ping` - bot alive hai ya nahi
- `/help` - commands ki list

Har command PC ki window me aur `control.log` file me log hota hai.

## Tg bot ke liye kya kya chahiye

1. Telegram me `@BotFather` se apna bot banao aur uska token lo. Token kisi ke saath share mat karo, chat me mat bhejo.
2. Apne bot ko Telegram par `/start` bhejo.
3. Windows PC par internet hona chahiye.

Chat ID manually pata karne ki zaroorat nahi hai; pairing code se chat apne aap pair ho jati hai.

## Setup

1. Installer chalao, ya zip extract karke ek folder me rakho.
2. Install folder me `config.json` kholo (installer pehli baar `config.example.json` se bana deta hai) aur sirf `bot_token` me apna BotFather token daalo. `authorized_chat_id` ko `0` hi rehne do.
3. `TelegramSafeControl.exe` chalao. Window me "Bot connected" aur ek pairing code dikhega.
4. Telegram par apne bot ko `/pair <code>` bhejo, jahan `<code>` PC window wala code hai. Pair hote hi chat ID `config.json` me apne aap save ho jayegi.
5. Ab `/help` bhej kar commands dekho.

Band karne ke liye PC par window close karo ya Ctrl+C dabao. Dobara pair karna ho to `config.json` me `authorized_chat_id` ko `0` karke exe dobara chalao.

## Safety notes

- Sirf apne PC par chalao.
- `config.json` me token hota hai; is file ko GitHub par upload ya share mat karo. Token kabhi chat me mat bhejo; galti se bhej diya ho to BotFather se `/revoke` karke naya token banao.
- App auto-start nahi hota; har baar tumhe khud chalana padega.
- Pair hone ke baad sirf tumhari chat ke commands obey hote hain; baaki sab ignore hote hain.

## Build (GitHub Actions)

Repo me push karne par `.github/workflows/build.yml` Windows runner par:

1. Go se `TelegramSafeControl.exe` build karta hai
2. Inno Setup se `TelegramSafeControl-Setup.exe` installer banata hai
3. Dono files ko workflow artifact ke roop me upload karta hai
4. `v*` tag push karne par GitHub Release me bhi attach karta hai

Local build ke liye Windows par Go install karke `build.bat` chalao.
