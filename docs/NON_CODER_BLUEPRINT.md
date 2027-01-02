# AeroDrive — Aasan Bhasha Mein Poora Deep-Dive Blueprint (Non-Coder Guide v2)

> **Status:** `v0.9.0-rc45` (Android `vc 64`, **6 clean Topics**)
> Ye guide tumhare liye (Founder / Product Owner) likhi gayi hai — bina confusing coding jargon ke, lekin har ek engineering decision ko **ekdum detail aur real-life examples** ke saath samjhaate hue. Isse tumhein 100% pata rahega ki **AeroDrive** andar se kaise chalta hai, har security rule kyun rakha gaya hai, aur AI (**Gemini Neon** + **Gemini Helium**) se step-by-step zero bugs ke saath app kaise banwana hai.

---

## 1. AeroDrive Asal Mein Kya Hai? (Big Picture)

Socho tumhare paas apna khud ka **Google Drive + Super-Secret Digital Locker (Vault)** hai, jiska unlimited storage tumhare apne private **Telegram Supergroup** par chalta hai — bina kisi monthly subscription aur bina kisi third-party server ke:

- **Zero SSD Wear (100% RAM-First Engine):** Baaki apps pehle tumhari 10 GB video ya folder ko tumhare laptop/phone ki SSD par temporary `.zip` ya `.part` file banakar copy karte hain (jisse SSD ghis jaati hai aur time double lagta hai). **AeroDrive ek bhi temporary file SSD par nahi likhta.** Sab kuch seedha RAM mein stream hokar Telegram chala jata hai aur agle millisecond RAM se saaf (purge) ho jata hai.
- **Superfast Speed — Account Ban Ke Bina:** Chahe tum apna akele ka Telegram account chalao ya 5–10 Telegram Bots ki team (Hybrid Bot Pool) bana lo, AeroDrive Telegram ke official rate-limits (`FLOOD_WAIT`, `20 msgs/min`) ko respect karte hue full internet speed nikalega.
- **10,000+ Files Par Bhi Makhan UI:** Chahe 10,000 photos aur videos hon, UI kabhi hang nahi hoga — 60 FPS scroll aur instant thumbnails.
- **Har OS Par Chalega (Cloud Builds Only):** Windows, Linux (`.deb`, `.rpm`, Arch, aur purane/tricky systems ke liye smart `AppImage`), Android APK, aur manual/debug ke liye seedha **Local Browser UI (`127.0.0.1`)**. Saari builds **GitHub Actions** (cloud) par apne aap banengi — tumhare PC ko load nahi padega.

---

## 2. Login, `api_id` / `api_hash` Security Aur Privacy Guarantee

### 2.1 Developer Ki Keys Share Kyun Nahi Karni?
- Bahut log galti se apni khud ki `api_id` / `api_hash` GitHub Secrets ya app ke andar daal dete hain. Agar koi ek stranger spam kar de, toh Telegram poori `api_id` ban kar deta hai aur sabka app band ho jata hai.
- **AeroDrive ka Rule:** Koi shared developer key nahi! Jab koi user pehli baar AeroDrive kholega, app use **3 aasan steps** mein guide karega:
  1. Ek clean trust screen samjhayega: *"Ye keys sirf tumhare device aur Telegram ke beech direct bridge hain — AeroDrive ka koi server nahi hai, tumhari keys kahin nahi jaati."*
  2. `my.telegram.org` ka link aur exact clicks batayega (1 minute ka kaam).
  3. Keys daalte hi AeroDrive unhein plaintext `.env` ya JSON mein **kabhi nahi** rakhega — seedha OS ke native locker (**Windows DPAPI**, **Linux Keyring / Machine-Encrypted Vault**, **Android Hardware KeyStore**) mein lock kar dega.
- **Login ke 2 Aasan Tareeke:**
  1. **Phone Number + OTP + 2FA Password**
  2. **QR Code Login** (Desktop/Browser par QR dikhega, apne phone ke Telegram se scan karo aur instant login!)

---

## 3. Telegram Ke Andar Data Kaise Organized Rahega?

Pehli baar login hote hi AeroDrive tumhare Telegram mein khud ek **Private Supergroup** banayega (`AeroDrive Storage`, jismein sirf tum — aur agar tum add karo toh tumhare 5–10 bots — admin honge). Uske andar **6 clean Topics (kamre)** honge:

1. **`#Normal-Drive`** — Tumhari normal files, 1.9 GB split parts, aur standalone `.zip` folders.
2. **`#Encrypted-Vault`** — Tumhara secret locker! Har upload sirf ek random naam wali `.vault` file (jaise `v_0194a8f...vault`) ke roop mein jayegi — Telegram ko file ka asli naam tak pata nahi chalega.
3. **`#Normal-VFS-Backups` & `#Vault-VFS-Backups`** — Tumhare folders aur files ka chhota sa "Nakshe wala register" (Database backups). Normal Drive ka compressed backup alag topic me jayega, aur Vault ka **100% encrypted `.vdb` backup** alag topic me jayega (plus thumbnails ke liye `#Thumbnails` aur `#Vault-Thumbnails`)!
4. **`#Thumbnails`** — Chhoti-chhoti preview photos ke ~1 MB packs (Normal aur Vault ke packs alag-alag).

---

## 4. Dual Database Secret (Vault Ke File Names Bhi 100% Secret!)

Pichle normal designs mein ek bada security leak hota hai: log files toh encrypt kar dete hain, par file names ek normal SQLite file mein chhod dete hain.

**AeroDrive v2 mein 2 bilkul alag Databases hain:**
1. **`normal_vfs.db` (Normal Drive):** Tumhare PC/Phone par local WAL mode mein rehta hai — app kholte hi 0.2 second mein bina password ke open ho jata hai.
2. **`vault_vfs.db` (Encrypted Vault):**
   - Ye kabhi bhi unencrypted form mein tumhari SSD ya Telegram par **exist hi nahi karta**!
   - Disk par aur Telegram par ye sirf ek locked **`.vdb` file** hota hai (tumhari Vault Master Key se encrypted).
   - Jaise hi tum Vault unlock karte ho, Go engine isse seedha **RAM ke andar (`:memory:` SQLite)** decrypt karke khol deta hai (10,000 files sirf ~3–5 MB RAM leti hain!).
   - Jaise hi Vault lock hota hai, RAM wala database turant mit jata hai.
- **Fast Maximum Compression (`VACUUM` + Zstd):** Dono databases ko backup karne se pehle khali jagah saaf (`VACUUM`) karke **Zstd** se compress kiya jata hai — 10 MB ka database sirf **~2 MB** ban jata hai aur sirf ~50 milliseconds lagte hain!

---

## 5. Superfast RAM Engine (`n` se `n+32`), 3 Upload Tareeke Aur Resume

### 5.1 Paani Ki Pipeline (Adaptive Ring Buffer)
- Telegram ki official max chunk size **512 KB** hai.
- Aaj ke fast fiber internet par agar sirf 1-2 chunks ready rakho toh workers wait karte rehte hain aur speed gir jaati hai.
- Isliye AeroDrive **Desktop par `n` se `n+32` chunks** (sirf 16 MB RAM mein) aur **Android par `n` se `n+12` chunks** (sirf 6 MB RAM mein) hamesha aage ready rakhta hai.
- Jaise hi ek worker 512 KB chunk Telegram par chadha deta hai, wo slot turant RAM se khaali (purge) hokar agle chunk ko de diya jata hai!
- **RAM Cap Guarantee:** Default **256 MB Desktop** aur **64 MB Android** (Settings mein kam-zyada kar sakte ho). RAM kabhi cap cross nahi karegi — zero hang!

### 5.2 Teeno Platforms Par Zero-Temp Upload Kaise Chalta Hai?
- **Desktop App:** Seedha tumhari file ko disk se padh kar RAM pipeline mein bhejta hai.
- **Browser Mode (`127.0.0.1`):** Browser real folder path nahi deta, isliye React seedha file stream ko Go ke RAM pipe mein bhejta hai — 0 temporary file!
- **Android App:** Android ke `SAFBridge` ke zariye phone ki file seedha Go engine ke RAM pipe mein jaati hai — phone ki storage mein duplicate copy nahi banti!

### 5.3 Multi-Bot Speed Ka Technical Fix (Per-Worker Cache)
- Telegram ka rule hai ki tumhare personal account ka "file ticket" (`access_hash` / `file_reference`) Bot #3 par nahi chalta.
- Isliye AeroDrive database mein sirf permanent address (`channel_id`, `message_id`) rakhta hai. Har bot apna ticket khud Telegram se nikaal kar apni RAM mein cache kar leta hai. Agar koi bot baad mein hata kar naye bots bhi lagao, purani saari files 100% bina dikkat chalengi!

### 5.4 Interrupted 10 GB Download Resume (Bina Temp File!)
- Maan lo tum 10 GB ki file download kar rahe ho aur **6.4 GB** par Wi-Fi chala gaya.
- AeroDrive har 4 MB par note karta rehta hai ki asli file mein kitne bytes save ho chuke hain (`flushed_bytes`).
- Internet aate hi AeroDrive seedha us file mein **6.4 GB** par jump (seek) karta hai aur aage ke 3.6 GB download karke poora kar deta hai — **0 temp file, 0 GB data waste!**

---

## 6. `.zip` Folders, `> 20` Files Auto-ZIP Rule Aur 1.9 GB Auto-Split

1. **Single File:** Seedha individual upload hoti hai (agar 1.9 GB se badi ho, jaise 8 GB movie, toh RAM mein live 1.9 GB ke hisson mein toot kar upload hoti hai aur download/stream par apne aap jud jaati hai).
2. **`2 se 20` Files Select Ki:** App puchega — *"Alag-alag upload karni hain ya `.zip` Virtual Folder banana hai?"*
3. **`20 se Zyada` Files Select Ki (Smart Rate-Limit Guard):**
   - Telegram ek group mein 1 minute mein sirf 20 messages allow karta hai. Agar tum 500 photos alag-alag daloge toh ~27 minute lag jayenge!
   - Isliye **20 se zyada files** select hote hi AeroDrive ek clean notice dikhayega (*"20+ files detected — auto-bundling into a seekable `.zip` virtual folder for fast upload"*) aur seedha superfast `.zip` folder bana kar upload kar dega!
4. **10 GB Folder -> Live Streaming `<= 1.9 GB` `.zip` Volumes:**
   - Poora folder pehle `.zip` banne ka wait **nahi** karega. 0 second par hi `Folder_vol1.zip` live RAM mein banna aur upload hona shuru ho jayega.
   - Jaise hi 1.9 GB poora hone wala hoga, engine cleanly `Folder_vol1.zip` close karega aur agle millisecond `Folder_vol2.zip` shuru kar dega.
   - Agar us folder ke andar koi ek akeli file hi 6 GB ki movie hui, toh wo cleanly 1.9 GB split parts mein upload hokar usi folder ke andar dikhegi!
5. **`.zip` Ke Andar Se 1 Photo / Video Turant Kaise Nikalta Hai?**
   - Upload ke waqt AeroDrive har andar wali file ka exact byte address (`inner_offset`) save kar leta hai.
   - Photos/Videos/PDFs `.zip` mein bina compression (`STORE` mode) jaate hain taaki turant seek aur play ho sakein; text/code files compress (`DEFLATE`) hokar jagah bachati hain.
   - Jab tum 1.9 GB `.zip` ke andar ki 1 photo kholte ho, AeroDrive **sirf wahi 3 MB** Telegram se kheenchta hai — poora `.zip` download nahi hota!

---

## 7. Zero-Bloat Thumbnails & Cloud Thumbnail Packs

Heavy apps 80 MB ka `ffmpeg` saath chipka dete hain jo Android aur Linux builds ko bhaari aur buggy bana deta hai. AeroDrive smart tareeka use karta hai:
- **Photos:** Go engine seedha RAM mein 8–15 KB ka WebP thumbnail bana deta hai.
- **Videos aur PDFs (App UI se upload par):** Tumhara browser/WebView khud hardware-accelerated `<video>` aur `pdf.js` se 50 milliseconds mein RAM mein thumbnail capture karke saath bhej deta hai — **0 MB extra binary bloat!**
- **PC-Sync Background Videos:** Agar PC par pehle se `ffmpeg` installed hai toh RAM pipe se thumbnail ban jayega; nahi hai toh clean Video icon dikhega aur jab tum pehli baar video khologe tab automatically thumbnail save ho jayega.
- **Cloud Thumbnail Packs (`#Thumbnails`):** 50–100 thumbnails ko mila kar ek ~1 MB ka Pack (`.atp` Normal / `.vatp` Encrypted Vault) Telegram par save hota hai. Agar local cache ud jaye ya tum naya laptop/phone lo, toh 2–5 seconds mein 10,000 thumbnails wapas aa jaate hain — bina asli badi files download kiye!

---

## 8. Encrypted Vault (Security, Auto-Lock & Android Fingerprint)

- **Single `.vault` File:** Telegram mein clutter nahi — har file ya volume sirf ek single `.vault` file ban kar jata hai.
- **VLC Streaming Inside Vault:** Us ek file ke andar data **64 KB ke locked blocks (AES-256-GCM)** mein hota hai, isliye Vault mein rakhi encrypted movie bhi bina poora download kiye VLC mein aage-peeche seek ho sakti hai!
- **Strong Password + 24-Word Recovery:**
  - Password min **10 characters** (1 Capital, 1 Small, 1 Number, 1 Symbol zaroori).
  - Setup par **24-word recovery phrase** milega (sirf Vault ke liye). Password bhool jao toh in 24 words se Vault khul kar naya password lag jayega, bina files dubara upload kiye!
- **Auto-Lock + RAM Wipe:** Default **2 minute** inactivity ya tab switch / screen lock par Vault lock ho jayega — RAM se Master Key aur `:memory:` database turant zero (`memzero`) ho jayenge!
- **Android Biometric (`Password` Button):**
  - Sirf hardware-bound **`BIOMETRIC_STRONG`** fingerprint chalega — OS ka PIN/Pattern bypass bilkul band rahega.
  - Fingerprint dialog mein niche chhota sa **`Password`** button aayega (8 characters, taaki under-display fingerprint sensor ke niche kabhi dab na jaye), jispar tap karte hi AeroDrive ka apna Vault Password khulega. Agar phone mein koi naya fingerprint add karega, toh biometric key apne aap expire ho jayegi!

---

## 9. Local-Only Bot Tokens (QR Code & `.aeroconfig` Transfer)

- Tumhare 5–10 Bot Tokens **kabhi bhi Telegram cloud par upload nahi honge** — maximum security! Har device par wo OS ke encrypted locker mein local rahenge.
- **PC se Phone par 10 Bots 2 Second Mein Kaise Laayein?**
  - Settings -> **Export Config**: Ek chhota transfer password daalo -> ya toh screen par **QR Code** dikhega (phone ke AeroDrive se scan karo!) ya ek password-protected **`.aeroconfig` file** ban jayegi.
  - Note: Sirf raw bot tokens aur settings transfer hoti hain — kabhi Telegram `auth_key` sessions nahi (taaki PC aur Android ek saath chalne par `AUTH_KEY_DUPLICATED` error kabhi na aaye).

---

## 10. Rich Media Player, VLC Fallback & Offline Read-Only Mode

- **Feature-Rich Video Player:** Keyboard shortcuts (`Space`, `J/K/L`, `F`, `M`), Speed (`0.5x–2x`), **Resume Playback** (jahan video chhodi thi wahin se shuru hogi!), **External `.srt` Subtitles** (same folder ki `.srt` apne aap detect hogi ya local `.srt` load karo!), aur agar koi heavy MKV/HEVC/AC3 file browser mein na chale toh turant **1-click "Play in VLC / External Player"** button!
- **Rich PDF & Image Viewer:** Built-in `pdf.js` viewer (search, zoom, page jump, text copy) aur smooth pan/zoom/rotate Image Lightbox.
- **Offline Read-Only Mode:** Internet na hone par bhi app 100% khulegi! Tum apne saare folders, `.zip` ke andar ki files, unlocked Vault, storage stats, instant search, aur cached thumbnails bina internet ke browse kar sakoge (bas download/upload buttons calmly "Offline" dikhayenge).

---

## 11. Safe Delete (30-Day Trash), Individual Dedup, Sync & Desktop Mount

- **Individual-File-Only BLAKE3 Dedup:** Sirf individual files ke liye exact fingerprint dedup chalega (`ref_count` safe delete ke saath). Folder `.zip` par dedup bilkul nahi hoga taaki app super light rahe aur har `.zip` standalone rahe.
- **30-Day Trash:** Delete karne par file 30 din Trash mein rahegi (`ref_count` kam nahi hoga). Permanent delete par hi `ref_count - 1` hoga, aur Telegram se asli file sirf tab delete hogi jab `ref_count == 0` ho (matlab doosre folder ki copy 100% safe!).
- **`.zip` Repack %:** Agar `.zip` ke andar se files delete karne par dead space tumhare set kiye `%` (default 30%, Settings mein 5–90%) ko cross kar jaye, toh 1-click **Repack** button bachi hui files ko RAM mein hi nayi saaf `.zip` bana kar purani delete kar dega.
- **Crash-Proof Sync:** Local instant save + 10s idle / 30s checkpoint par tiny Zstd Delta Log upload + har 20 changes ya app close par `VACUUM`+Zstd full Snapshot (**7 Daily / 4 Weekly / 5 Manual / 0 Monthly** retention policy — `7D / 4W / 5M / 0Mo`; purane auto-delete) + Conflict Diff Modal + manual Pull/Push button.
- **Hybrid Smart Desktop Mount (Desktop Only — Android Par Nahi):**
  - Linux par **100% Pure Go (`go-fuse/v2`)** aur Windows par optional **WinFsp** (currently a stub in `backend/internal/mount/mount_windows.go` until native WinFsp filesystem callbacks are implemented).
  - Idle hone par 60 sec baad RAM LRU cache **0 MB** ho jata hai.
  - Explorer/Nautilus se seedha open, VLC stream, drag-drop upload, rename, delete sab chalega!
  - **In-Place Edit (25 MB Cap):** 25 MB tak ki files (Settings mein 10–50 MB) seedha open karke `Ctrl+S` kar sakte ho. **Har baar** clear warning aayegi ki poori file re-upload hogi aur bandwidth lagega — agar nahi chahiye toh Settings mein 1 switch se hamesha ke liye band kar sakte ho!
- **Smart Linux AppImage GPU Guard:** Healthy AMD/Intel Linux systems par full GPU acceleration chalegi (zero lag); sirf risky NVIDIA+Wayland ya missing-GPU setups par (ya `--safe-gpu` flag se) software rendering auto-ON hogi taaki blank screen kabhi na aaye!

---

## 12. AI (Gemini Neon + Helium) Se Low Tokens Mein App Banwane Ka Exact Tareeka *(Historical Workflow Note)*

1. Local workspace mein tracked files (`AGENTS.md`, `docs/*`) ke saath optional local/gitignored context files (`BLUEPRINT.md`, `memory/*`) rakhe ja sakte hain (Git repo mein ye local planning files tracked nahi hain).
2. **Har coding cycle mein ye 3 steps follow karo:**
   - **Step 1 (Gemini Neon — Dimag / Planner):** Neon ko bolo: *"Read `AGENTS.md`, aur (agar local workspace mein ho) `memory/STATE.md`, `memory/CONTRACTS.md` aur `BLUEPRINT.md` ka relevant section, aur agla micro-task `memory/CURRENT_TASK.md` mein likh do."*
   - **Step 2 (Gemini Helium — Haath / Fast Worker):** Helium ko bolo: *"Follow `AGENTS.md` strictly and execute `memory/CURRENT_TASK.md`."* Helium sirf 2–4 chhoti files (har file `<= 250–300` lines) edit karega, `go test` / `tsc` pass karega, aur agar `memory/` present ho toh usay (including last 25 `CHANGELOG.md` entries) apne aap update kar dega.
   - **Step 3 (Neon Diff Review + GitHub Push):** Code push karo -> GitHub Actions CI (`ci.yml`) automatically tests aur 300-line cap verify kar lega!
