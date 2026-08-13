# Executive Summary  
BitBites will be a **portable NAS/backup appliance** based on a Raspberry Pi Zero 2 W.  It will automatically mirror user data (photos, videos, documents, music) from a mobile device (Android/iOS) to one or more SD cards, with a Go back end and an Expo/React Native front end.  Key features include **automatic directory backup**, **media gallery with backup status and maps**, **virtual albums**, **document storage with folders/tags**, **music library with streaming player/playlists**, and simple first-user-as-admin authentication.  To ensure reliability on multiple SD cards, we will design a **multi-disk storage layer** (e.g. using Btrfs or Linux software RAID) with redundancy (mirroring, erasure coding, etc.) so that data survives an SD failure.  Security (hashed passwords, optional disk encryption) and failure-resilience (journaled writes, resume on power loss) are built-in.  

This report details the **product requirements**, hardware/SD setup, system architecture, data models (ER diagram, schema), storage layout, backup algorithms (scanning, hashing, dedupe, resume, verification), scheduling and transport (Wi‑Fi, USB), Go backend structure (modules, APIs with example endpoints), Expo front-end design (navigation, screens), communication (REST + WebSockets), background workers, media processing (thumbnails, video), music streaming (HTTP range requests), security (auth, encryption, path checks), monitoring (storage thresholds), multi‑SD redundancy strategies (RAID1/mirroring, etc. with pros/cons table), testing, deployment on the Pi (images, OTA), performance/power considerations, MVP plan with timeline (Gantt), risk mitigation, and final deliverables (code, scripts, configs, sample data, guides).  

The goal is a **comprehensive, practical design** for a robust, user-friendly backup device.  Wherever possible we use proven open-source technologies (Go stdlib, SQLite, ext4/Btrfs, Linux md/LVM, React Navigation, Expo Audio, etc.) and follow best practices.  We assume no fixed SD size or count, so design choices are general.  

# 1. Product Requirements  
- **Automatic Backup:** Continuously (or on schedule) back up files from a user-selected directory on the mobile device.  Detect new/changed files, hash and dedupe them, copy to the Pi, and mark backup status.  
- **Gallery (Photos/Videos):** Show all backed-up and pending images/videos.  Indicate backup status (e.g. ✔ for done, … for pending).  Allow viewing full-size, playing videos, and browsing.  Support **Albums** (user-defined virtual collections of photos/videos).  Extract EXIF (including GPS) to show photos on a **map** and allow map navigation of images.  
- **Document Backup:** Store user documents (PDF, DOCX, etc.).  Allow organizing in folders and by tags.  Support text search (e.g. by filename or extracted text if OCR added later).  
- **Music Library:** Allow uploading user’s music files (MP3 etc.).  Automatically read metadata (ID3 tags: title/artist/album/genre).  Provide **playlist** management and an in-app audio player.  Stream songs from the Pi over HTTP (using “Accept-Ranges” for seeking).  
- **Authentication:** On first use, app shows a “Create Admin” screen.  That user becomes **admin**.  Later users must log in (simple username+password).  Only admin can add/delete other users, or change device settings.  
- **Multi-User Support:** Users can have separate data views.  (Or optionally, one “private” gallery per user.)  Each user’s backup is isolated in DB (by user_id).  
- **SD Storage Separation:** Use **two SD cards** (or more) in the Pi: one boot/system (OS + app), one or more for user data.  Secondary SD(s) hold all user files.  Design so SD1 (system) is replaceable/upgradable without touching data.  
- **Multi‑SD Redundancy:** If more than one data SD is present, implement redundancy (e.g. RAID1 mirror, Btrfs multi-device, erasure coding, or scheduled mirroring) so data remains safe if a card fails.  Support hot-swap and auto-rebalance if cards are added/removed.  
- **User Interface (App):** Mobile front end (Expo/React Native) with screens for Gallery, Albums, Documents, Music, and Settings.  Web support via Expo web or separate UI.  Use **React Navigation** (stacks/tabs) for screen flow.  
- **Backend:** Go (golang) server with RESTful JSON API (for mobile and web clients).  SQLite for metadata, and filesystem for actual files.  Workers handle background scanning and backup.  Use Go modules, clean project structure.  
- **Transport:** Primarily **Wi-Fi**.  Optionally allow USB (e.g. OTG) or local network backup.  Enable Pi to either host a Wi-Fi hotspot or join existing network; phone connects to Pi’s REST API.  
- **Scheduling:** Users choose backup frequency (e.g. every 5–30 minutes, or manual).  Backup runs in background (not blocking UI).  Optionally only on Wi-Fi or charging.  
- **Thumbnails:** Generate photo/video thumbnails/previews on ingestion for fast UI (avoid loading 12MP images each time).  Possibly low-res preview vs full image.  
- **Storage Monitoring:** Continuously monitor SD capacity.  Warn user at e.g. 80% and 90%.  Prevent backup when full.  
- **Failure Recovery:** On power loss or crash, resume incomplete backup (track each file’s status: pending, copying, verifying, done, failed).  Use atomic moves and fsync to avoid corruption.  

# 2. Hardware & SD Architecture  
- **Pi Model:** Raspberry Pi Zero 2 W (1GHz quad‑core, 512MB RAM, Wi-Fi).  Only one built‑in SD slot (use for OS).  For additional cards, use USB SD-card readers (via OTG).  Can also attach USB HDD/SSD.  Ensure adequate power (zero 2 requires external 5V supply ~2A).  
- **SD1 (System):** Contains Raspberry Pi OS (64-bit is recommended for future addressability), the Go server binary, web assets, and SQLite DB.  Partition scheme: e.g.  `/boot` (FAT) + `/` (ext4) on SD1.  Mount system read-write on ext4 or Btrfs (if using Btrfs features).  
- **SD2…SDn (Data Cards):** One or more cards for user data.  Format either ext4 or **Btrfs**.  If Btrfs, can create a multi-device volume (e.g. `mkfs.btrfs -d raid1 -m raid1 /dev/sdX ...`) to mirror across cards.  If ext4, use Linux mdadm RAID or LVM.  Options (see Sec. 16): RAID1 mirror, RAID0/stripe (for speed, but at risk of data loss), RAID10, JBOD (concatenate), or erasure coding (software like ZFS is heavy).   
- **Mounting:** Use **UUIDs** in `/etc/fstab` for persistent mounts.  For example, after formatting, `blkid` to get each filesystem’s UUID, then in fstab use lines like `UUID=xyz /mnt/data btrfs defaults,nofail 0 0`.  Use `nofail` so Pi will boot even if a data card is missing.  For Btrfs, one mount point (e.g. `/mnt/data`) covers all devices in the pool.  Otherwise, mount individual devices as `/mnt/data1`, `/mnt/data2`, etc.  The system should auto-detect new card (via `udev`) and add to array if needed.  

- **Hot-swap Support:**   If SD cards may be inserted/removed while running, the software must handle it.  For RAID1 (mdadm or Btrfs), removing a mirror device will degrade but keep running; reinserting (or replacing) allows resync.  For ext4, one could use LVM’s mirror.  The Pi can detect via `blkid`/`lsblk` changes or `inotify` on `/dev`.  If we use Btrfs RAID, adding a disk to Btrfs pool (e.g. `btrfs device add`) and balancing is possible.  We should provide user commands (or UI) to add/remove cards safely.  

- **Redundancy Strategy:** Detailed in Sec. 16.  Likely start with **RAID1 mirror** (two cards) or **Btrfs raid1**.  For three or more, Btrfs n-way mirror or RAID5/6 (parity) could be used, but beware performance hit on Pi Zero.  Alternatively, simple duplication (copy each file to all cards) could be done in software (like a copy-on-write to second card).  We will compare these options in Sec. 16 (table).  

- **Filesystem Choice:** Ext4 is stable, Btrfs adds multi-disk + snapshot features.  Given Pi’s limited RAM, ext4 + mdadm is simplest.  Btrfs has overhead but gives built-in RAID and checksums.  For metadata integrity, ext4 with journal is good; Btrfs (with `btrfs scrub`) also does checksums.  The reference project used Btrfs on Pi4.  

# 3. System Architecture  
Overall architecture (see diagram):

```plaintext
[Android/iOS App]   <---HTTP/JSON/WebSocket--->  [Go Server on Pi Zero]  ---→ [SQLite DB + File System (SD cards)]
```

Key components:  

- **Mobile App (Expo React Native):** Android (and iOS/web) client.  Implements UI screens (login, gallery, documents, music, settings).  Uses a REST API to communicate with the Go server.  Also initiates file uploads for backup.  Uses React Navigation (stack/tab).  

- **Go Back-End:** Single monolith serving all clients (mobile and web).  Listens on HTTP (optionally behind TLS).  Contains modules for:
  - **Auth** (login/register, JWT or token sessions).
  - **Gallery** (list files, status, map).
  - **Backup Engine** (scanner, queue, copy, verify).
  - **Albums** (CRUD on virtual albums).
  - **Documents** (folders/tags, search).
  - **Music** (upload, metadata, streaming).
  - **Users** (manage users, roles).
  - **Settings/Device** (backup schedule, directories, storage info).
  - **Workers & Scheduler** (background tasks, timers).
  - **Communication** (REST handlers, WebSocket for real-time status).
  - **Storage Layer** (abstraction for file I/O on SD cards).
  
- **Database:** SQLite (embedded), storing metadata (users, files, albums, tags, songs, playlists, backup jobs, settings).  Chosen for simplicity and Pi friendliness.

- **File Storage:** On SD2+, raw files.  Likely directory structure (e.g. `/data/photos/`, `/data/videos/`, `/data/docs/`, `/data/music/`).  The Go storage module abstracts reading/writing on ext4/Btrfs.  

- **Network:** Pi Zero 2 W has Wi-Fi only.  We can run Pi either in AP mode (app connects to Pi’s own hotspot) or client mode (joins LAN).  The backup “Transport” could be HTTP uploads from app to Pi’s API.  We may also consider WebSocket for push (e.g. progress updates) or even gRPC, but HTTP/JSON is simplest.  For offline use, USB OTG mode could allow Pi to see phone storage (MTP or USB Mass Storage) and run backup locally.  We should plan API-agnostic file transfer layer so if USB mode is added later it can reuse the same copy routines.  

- **Authentication Flow:** On first boot with no users, any API call to /auth/* without a session will let the app register the first admin account.  Afterwards, all actions require login (returning a token).  Session tokens (e.g. JWT or secure cookie) identify the user for all requests.  Admin user can create/delete other accounts via API.  Use industry-standard password hashing (bcrypt/Argon2) and protect APIs with middleware.  

- **Interface Diagram:**  

```mermaid
graph LR
    A[Android App] --HTTPS/JSON--> B(Go Server)
    B --> C[SQLite DB]
    B --File I/O--> D[SD Card 2+ (Photos/Videos/...)]
    B --> E[Background Workers]
    B --WebSocket--> A
```

# 4. Database Schema (ER Diagram)  
We design relational tables for users, media, albums, documents, songs, playlists, etc.  (See ER below, or the schema table after it.)  

```mermaid
erDiagram
    USER {
      int id PK
      string username
      string password_hash
      bool is_admin
    }
    ALBUM {
      int id PK
      int user_id FK
      string name
    }
    ALBUM_ITEM {
      int album_id FK
      int file_id FK
    }
    FILE {
      int id PK
      int user_id FK
      string filename
      string path
      string mime_type
      int size
      string sha256
      enum media_type  "photo/video"
    }
    DOCUMENT {
      int id PK
      int user_id FK
      string filename
      string path
      int folder_id FK
    }
    FOLDER {
      int id PK
      int user_id FK
      string name
    }
    TAG {
      int id PK
      string name
    }
    DOCUMENT_TAG {
      int document_id FK
      int tag_id FK
    }
    SONG {
      int id PK
      int user_id FK
      string filename
      string path
      string title
      string artist
      string album
      string genre
      int duration
    }
    PLAYLIST {
      int id PK
      int user_id FK
      string name
    }
    PLAYLIST_ITEM {
      int playlist_id FK
      int song_id FK
      int track_order
    }
    USER ||--o{ ALBUM : "owns"
    ALBUM ||--o{ ALBUM_ITEM : "contains"
    FILE ||--o{ ALBUM_ITEM : "in album"
    USER ||--o{ DOCUMENT : "owns"
    FOLDER ||--o{ DOCUMENT : "contains"
    DOCUMENT ||--o{ DOCUMENT_TAG : "tagged"
    TAG ||--o{ DOCUMENT_TAG : "assigned to"
    USER ||--o{ SONG : "owns"
    PLAYLIST ||--o{ PLAYLIST_ITEM : "includes"
    SONG ||--o{ PLAYLIST_ITEM : "in playlist"
    USER ||--o{ PLAYLIST : "creates"
```

This diagram shows primary keys (PK) and foreign keys (FK).  It enforces “one-to-many” relations (e.g. one user → many albums) and many-to-many via join tables (e.g. `ALBUM_ITEM`, `DOCUMENT_TAG`, `PLAYLIST_ITEM`).  

The main tables and fields (for quick reference) can be summarized as:  

| Table         | Fields (Type)                             | Notes                                |
|---------------|-------------------------------------------|--------------------------------------|
| **users**     | `id PK`, `username`, `password_hash`, `is_admin` | One row per user.                    |
| **files**     | `id PK`, `user_id FK`, `filename`, `path`, `mime_type`, `size`, `sha256`, `media_type` | For photos/videos (media_type).      |
| **albums**    | `id PK`, `user_id FK`, `name`            | User-created albums.                 |
| **album_items** | `album_id FK`, `file_id FK`           | Many-to-many join (album ↔ file).    |
| **folders**   | `id PK`, `user_id FK`, `name`            | For organizing documents.            |
| **documents** | `id PK`, `user_id FK`, `filename`, `path`, `folder_id FK` | User documents in folders.           |
| **tags**      | `id PK`, `name`                          | For labeling documents.              |
| **document_tags** | `document_id FK`, `tag_id FK`       | Many-to-many join (doc ↔ tag).       |
| **songs**     | `id PK`, `user_id FK`, `filename`, `path`, `title`, `artist`, `album`, `genre`, `duration` | Music library entries. |
| **playlists** | `id PK`, `user_id FK`, `name`            | User playlists.                      |
| **playlist_items** | `playlist_id FK`, `song_id FK`, `track_order` | Song order in a playlist.  |
| **backup_jobs** | `id PK`, `user_id FK`, `source_path`, `status`, `started_at`, `finished_at` | (Optional) tracks each scan/backup run. |
| **backup_items** | `job_id FK`, `file_id FK`, `status`  | (Optional) tracks per-file backup progress. |

This schema is a starting point.  For example, actual file paths on SD may not need to be stored (we use a root path + filename), but it’s convenient.  Using **UUIDs or auto-increment** for PKs is fine (the mermaid uses `int` as placeholder).  

# 5. Storage Layout and File Naming  
- **Directory Structure on SD:** We’ll create top-level data directories, e.g.:
  ```
  /mnt/data/
    photos/    (original images)
    videos/    (original videos)
    photos/thumbs/   (auto-generated thumbnails)
    videos/thumbs/
    documents/ 
    music/
    music/artwork/ (album art, if any)
  ```
  Files are named by a combination of safe IDs or hashes, not relying on original names (to avoid conflicts).  For example, use a UUID or incremental ID from DB (e.g. `file_<id>.jpg`).  The DB maps that ID to original filename for display.  Thumbnails can be named consistently (e.g. same ID with `_thumb`).  This avoids path traversal issues and duplicates.  

- **Multiple SD Distribution:** If multiple SD cards are used non-RAID (e.g. JBOD), we could stripe or round-robin files across cards.  For example, alternate storing each file on SD2, SD3, etc.  But better is RAID or mirror (explained later).  If using RAID1 or Btrfs, the filesystem handles data placement; we only write to the mount point `/mnt/data`.  

- **Naming:** On the SD we avoid spaces/special chars.  E.g. `/photos/00012345.jpg` where `00012345` is DB primary key or a short hash.  Maintain a separate field `original_filename` in DB for display.  For multi-card, if using simple copy: we just mirror each file path on each card (same name).  If striping, could allocate alternate numbers on each card (complex; skip).  

- **Backup Files vs Originals:** For backup, we copy from the phone’s directory to SD.  We should preserve file content exactly (so we can verify with hash).  We will not move or delete phone files unless the user explicitly says “delete after backup”.  We may optionally support a “prune” setting (auto-delete old files on source) in future.  

# 6. Backup Algorithm  
The core backup flow:
1. **Scan Source:** Every *X* minutes (configurable), scan the selected directory on the phone (or storage).  On Android, this could be done by the app reading the file list (expo-file-system), or by Pi if connected via network mount/USB.  The scan computes metadata for each file: filepath, last-modified time, size, and a quick hash or fingerprint (e.g. SHA-256 or CRC).  
2. **Compare to DB:** For each file, check if we have a record in SQLite (matching path or hash).  If new or changed (mtime larger or hash differs), mark it for backup.  Also identify files that were deleted (in DB but not in source) if we support pruning.  
3. **Queue Backup:** For each new/changed file, create a job or queue entry.  (We can mark status as `PENDING` in DB.)  
4. **Copy Data:** Using a background worker, copy the file to SD (to a temp name first).  After copy completes, compute its SHA-256 (or another checksum).  Compare to source hash to verify integrity.  If it matches, rename it to final name; else mark as `FAILED`.  Update DB status to `COMPLETED` on success or `ERROR` on fail.  
5. **Resume on Restart:** If Power fails in middle, at next launch we see any files in `COPYING` or `VERIFYING` state.  We can resume copying from beginning or skip completed chunks (if using range).  But simplest: copy from start and skip already verified files (by hash match and size).  Our status table ensures we don’t restart everything from zero, only incomplete ones.  
6. **Deduplication:** To avoid storing duplicates, we can check if a file’s SHA-256 already exists (perhaps from a different source path).  If identical, we could either skip storing a new copy (and just link it into albums) or still store and waste space.  A true dedupe on Pi is possible by hard-linking or union FS, but may be complex.  At least we can detect and warn.  
7. **Hashing:** SHA-256 is heavy but safe.  For large videos, one could use SHA-1 or even just file size+timestamp as a fast heuristic.  We might use SHA-256 for verification and a faster method for change detection (compare size+mtime first, hash only if needed).  
8. **Backup Status:** The Gallery UI queries backup status per file.  We maintain states like `NEW` (file present on phone, not backed up), `BACKED_UP`, `IN_PROGRESS`, `FAILED`.  The UI can show icons/overlays accordingly.  

Throughout, avoid copying within HTTP request handlers.  The REST call to initiate backup should just enqueue and return immediately.  A separate Goroutine or worker pool handles the actual file I/O.  We also throttle concurrency (e.g. max 1-2 concurrent file copies on Pi Zero to avoid saturating CPU/IO).  

# 7. Backup Scheduling & Transport  
- **Scheduling:** Allow user to set interval (e.g. 5, 15, 30 min, 1h).  Implement via a Go ticker or cron-like scheduler.  The scheduler should run when the Pi is powered on.  In addition, the mobile app could trigger an on-demand backup via API “POST /backup/start”.  
- **Connection Method:** 
  - *Wi-Fi:* The Pi can run its own Wi-Fi hotspot (SSIDs like “BitBites-XXXX”) so phones can connect directly even offline.  Alternatively, configure Pi to join the home Wi-Fi.  The mobile app will connect to the Pi’s IP (which we can discover via mDNS or by manual IP).  The app will then use HTTP REST calls to upload new files: for example `POST /api/v1/upload` with multipart form data.  
  - *USB:* For Android phones, if connected via USB, we could use **MTP/PTP** or enable USB mass storage (rare now).  If MTP, the Pi would need an MTP client (via `jmtpfs` or `simple-mtpfs`) to mount the phone’s storage, then scan it.  This is more complex to implement; initial MVP will focus on network.  
  - *Local Network:* If Pi is on LAN, and app on LAN, use local IP.  Ensure firewall port open (default 80/443 or custom).  Use mDNS (`bitbites.local`) for discovery.  
- **Data Transfer Protocol:** Use plain HTTPS or HTTP (with token auth).  For file upload, support **HTTP range** or chunked upload for large videos.  The server should respond with `Accept-Ranges: bytes` to allow seeking (as recommended for streaming).  
- **Background Execution:** On Android, continuous background upload (with Expo) is tricky due to OS limits.  We may rely on expo-background-fetch or a periodic task to push new files.  Alternatively, the app can schedule an alarm (if ejected to bare RN) to run backup.  iOS background tasks are more restrictive.  We might require the user to open the app periodically to trigger backup.  (This is a limitation of Expo/React Native.)  
- **Media Scanning:** On Android, we need READ_EXTERNAL_STORAGE permissions to list files.  The Expo `MediaLibrary` API could list images/videos with metadata.  For documents/music, `expo-file-system` with URI paths works.  The app will maintain a list of “selected directories” and scan them.  Every run, it calls the Go API to check existing files (by hash or mtime) and then uploads deltas.  

# 8. Go Backend Design  
We structure the Go project with modularity:

```
bitbites/
├─ cmd/bitbites-server/main.go      # initializes, loads config, starts server
├─ internal/
│   ├─ auth/                       # auth logic (login, register, JWT)
│   ├─ users/                      # admin user management
│   ├─ files/                      # file metadata, scanning, storage interface
│   ├─ gallery/                    # photo/video listing, map, EXIF
│   ├─ albums/                     # album CRUD
│   ├─ documents/                  # docs CRUD, search, tags
│   ├─ music/                      # songs, playlists, streaming
│   ├─ backup/                     # backup scheduler, workers, jobs
│   ├─ settings/                   # app/device settings (backup interval, dirs)
│   ├─ database/                   # DB connection and migrations
│   ├─ storage/                    # interface for filesystem on SDs
│   └─ device/                     # device info, storage usage, CPU load
├─ api/
│   ├─ handlers/                   # HTTP handler functions
│   ├─ middleware/                 # auth middleware, logging, CORS
│   └─ routes.go                   # route definitions
├─ migrations/                     # SQL schema migrations (if using goose or similar)
├─ config/bitbites.yaml            # example config (port, backup dirs, thresholds)
└─ go.mod
```

- **cmd/bitbites-server:** sets up logging, reads `config.yaml`, opens DB, runs any migrations, starts HTTP server (e.g. using `http.Server` or Gin/Echo).  
- **internal/database:** wraps SQLite with a connection pool (though SQLite is file-based). Provides simple query functions or uses an ORM like GORM (though raw SQL with `database/sql` is fine).  Migrate tables for users, files, etc. on startup.  
- **Auth:** Uses e.g. JWT tokens (via `github.com/dgrijalva/jwt-go`) or Go’s `Context` with sessions.  Registration (first user becomes admin).  
- **API handlers:** For each resource:
  - `POST /api/v1/auth/register`, `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`, `GET /api/v1/auth/me`.  
  - `GET /api/v1/gallery` (list media with backup status), `GET /api/v1/gallery/{id}`, `POST /api/v1/gallery/upload` etc.  
  - `GET/POST/PUT/DELETE /api/v1/albums`, plus endpoints to add/remove items (see table below).  
  - `GET/POST /api/v1/documents`, plus tags: e.g. `POST /api/v1/documents/{id}/tags`.  
  - `GET /api/v1/music`, `POST /api/v1/music/upload`, `GET /api/v1/music/{id}/stream` (range support), and playlist routes.  
  - `GET /api/v1/backup/status`, `POST /api/v1/backup/start/stop`, etc.  
  - `GET /api/v1/device` (show storage usage, network, CPU, temperature).  
  - `GET/PUT /api/v1/settings` (backup interval, directories, thresholds).  
  All handlers decode JSON, call internal logic, and return JSON responses (with standard `{success:bool, data, error}` format).  

- **API Example (Requests/Responses):**  

  **Login:**  
  ```
  POST /api/v1/auth/login
  { "username":"alice", "password":"secret" }
  → 200 OK, { "token":"<jwt>", "user":{"username":"alice","is_admin":true} }
  ```  

  **List Photos:**  
  ```
  GET /api/v1/gallery?type=photo
  → 200 OK, [
      { "id": 123, "filename":"IMG_001.jpg", "status":"BACKED_UP", "thumbnail_url":"/thumbs/123.jpg", ... },
      ...
    ]
  ```  

  **Start Backup:**  
  ```
  POST /api/v1/backup/start
  { "source_dir":"/DCIM/Camera" }
  → 202 Accepted, { "job_id": 456 }
  ```  

- **Middleware:** JWT auth middleware secures endpoints (except register/login).  CORS to allow Expo dev, etc.  Logging middleware logs requests.  

- **Storage Abstraction:** An interface for file operations: `SaveFile(src, dest)`, `OpenFile(path)`, `DeleteFile`, `GetFileInfo`, etc.  Implementation uses the local filesystem (ext4/Btrfs) on SD.  This allows future expansion (e.g. S3 sync).  

- **Project Structure:** Keeping code in `internal/` avoids exposing internals.  Use Go modules and vetting.  Keep handlers thin; business logic in internal packages.  

# 9. API Endpoints Summary  
(For brevity, only core endpoints and typical request/response shown. Authentication tokens (e.g. in Authorization header) are assumed.)  

| Endpoint                    | Method | Description                       | Request Body Example                    | Response Example                 |
|-----------------------------|--------|-----------------------------------|-----------------------------------------|----------------------------------|
| **Auth/User**               |        |                                   |                                         |                                  |
| POST `/api/v1/auth/register`| POST   | Register first user (admin)       | `{ "username":"admin","password":"pw" }`| `{ "user": {...}, "token":"..." }` |
| POST `/api/v1/auth/login`   | POST   | Login                             | `{ "username":"alice","password":"pw" }`| `{ "user": {...}, "token":"..." }` |
| POST `/api/v1/auth/logout`  | POST   | Logout                            | —                                       | `{ success: true }`              |
| GET  `/api/v1/users`        | GET    | List users (admin only)           | —                                       | `[ {id,username,is_admin}, ... ]`|
| POST `/api/v1/users`        | POST   | Create user (admin)               | `{ "username":"bob","password":"x" }`   | `{ "user": {id,..} }`            |
| DELETE `/api/v1/users/:id`  | DELETE | Delete user (admin)               | —                                       | `{ success: true }`              |
| **Gallery/Media**           |        |                                   |                                         |                                  |
| GET  `/api/v1/gallery`      | GET    | List all media (with filter)      | — (query: type=photo/video)            | `[ {id,name,status,thumb_url,...}, ... ]` |
| GET  `/api/v1/gallery/:id`  | GET    | Get media details (incl. URL)     | —                                       | `{id,name,type,path,...}`        |
| DELETE `/api/v1/gallery/:id`| DELETE | Remove media (delete file)        | —                                       | `{ success: true }`              |
| **Albums**                  |        |                                   |                                         |                                  |
| GET  `/api/v1/albums`       | GET    | List albums                       | —                                       | `[ {id,name}, ... ]`             |
| POST `/api/v1/albums`       | POST   | Create album                      | `{ "name":"Vacation" }`                 | `{ "album": {id,name} }`         |
| GET  `/api/v1/albums/:id`   | GET    | Get album (incl. media list)      | —                                       | `{ id,name,items:[fileId,...] }` |
| PUT  `/api/v1/albums/:id`   | PUT    | Rename album                      | `{ "name":"New Name" }`                 | `{ "album": {...} }`             |
| DELETE `/api/v1/albums/:id` | DELETE | Delete album                      | —                                       | `{ success: true }`              |
| POST `/api/v1/albums/:id/items` | POST| Add media to album                | `{ "file_id":123 }`                     | `{ success: true }`              |
| DELETE `/api/v1/albums/:id/items/:fileId` | DELETE | Remove media from album | —                      | `{ success: true }`              |
| **Backup**                  |        |                                   |                                         |                                  |
| GET  `/api/v1/backup/status`| GET    | Get current backup status/progress| —                                       | `{ running:false, last_job: {...} }` |
| POST `/api/v1/backup/start` | POST   | Manually start backup scan        | `{ "source":"DCIM/Camera" }`            | `{ "job_id":456 }`               |
| POST `/api/v1/backup/pause` | POST   | Pause automatic backup            | —                                       | `{ success: true }`              |
| POST `/api/v1/backup/resume`| POST   | Resume backup                     | —                                       | `{ success: true }`              |
| **Documents**               |        |                                   |                                         |                                  |
| GET  `/api/v1/documents`    | GET    | List documents (with folders/tags)| —                                       | `[ {id,name,tags:[...],folder:...}, ... ]` |
| POST `/api/v1/documents`    | POST   | Upload new document               | Form-data with file & metadata          | `{ "document": {id, ...} }`      |
| GET  `/api/v1/documents/:id`| GET    | Download/view document            | —                                       | (file stream or link)            |
| DELETE `/api/v1/documents/:id`|DELETE| Delete document                  | —                                       | `{ success: true }`              |
| POST `/api/v1/documents/:id/tags` | POST | Add tag to document            | `{ "tag":"invoice" }`                   | `{ success: true }`              |
| **Music**                   |        |                                   |                                         |                                  |
| GET  `/api/v1/music`        | GET    | List songs/albums/artists        | —                                       | `[ {id,title,artist, ...}, ... ]`|
| POST `/api/v1/music/upload` | POST   | Upload a song file                | Form-data with MP3 file                 | `{ "song": {id, ...} }`          |
| GET  `/api/v1/music/:id/stream` | GET | Stream a song (with Range)      | (Range headers ok)                      | (MP3 binary stream)              |
| GET  `/api/v1/playlists`    | GET    | List playlists                    | —                                       | `[ {id,name}, ... ]`             |
| POST `/api/v1/playlists`    | POST   | Create playlist                   | `{ "name":"My Playlist" }`              | `{ "playlist": {id,name} }`      |
| POST `/api/v1/playlists/:id/items` | POST | Add song to playlist        | `{ "song_id":789 }`                     | `{ success: true }`              |

(Other endpoints: Settings/Device info, etc.)  All request/response examples are illustrative.  The actual API should follow RESTful conventions and use JSON with proper status codes.  

# 10. React Native (Expo) App Architecture & Screens  
- **Structure:** Use a standard Expo-managed React Native project.  Organize code as:
  ```
  App.js
  src/
    components/      # reusable UI (e.g. PhotoGrid, PlayerControls, FolderList)
    navigation/      # React Navigation stacks and tabs
    screens/         # GalleryScreen, AlbumsScreen, DocumentsScreen, MusicScreen, SettingsScreen, LoginScreen, etc.
    services/        # apiClient.ts (for HTTP calls), authService, backupService
    redux/ (or Context)  # state management if needed
    utils/           # helpers (date formatting, error handling)
    assets/          # icons, images
  ```
- **Navigation Flow:** On launch:
  - If no user exists, show **RegisterScreen**.  
  - Else show **LoginScreen**.  
  - After login, show main bottom tab navigator with: **Gallery**, **Documents**, **Music**, **Albums**, **Settings**. (Some roles may hide certain tabs.)
  - *Gallery* tab: sub-tabs or filters for All, Photos, Videos, Map, Backup Status.  
  - *Documents* tab: list of folders or tags.  
  - *Music* tab: list songs, with an embedded audio player at bottom.  
  - *Albums* tab: list user albums.  
  - *Settings* tab: backup settings (frequency, directory), user management (admin only), device status.  

- **API Client:** Use `axios` or `fetch`.  Create an `apiClient` singleton to include the auth token in headers.  All screens call `apiClient.get/post(...)` to the Go API.  

- **Data Flow:** On each screen mount, fetch data via API and store in state.  E.g. GalleryScreen calls GET `/gallery`.  Use flat lists/grids (e.g. `FlatList`) to render images.  For playback, use `expo-av` or `expo-audio`.  When user adds a song or document, show file picker (Expo’s DocumentPicker/ImagePicker).  

- **Background:** For backup, the app can use `expo-task-manager` and `expo-background-fetch` to periodically wake up and call the backup API (if this project ejects or upgrades to the new APIs, since `expo-background-fetch` is being replaced).  Alternatively, simply call `BackupService.start()` in app startup and rely on the Go scheduler (easier).  

- **Offline Mode:** Cache some data locally (e.g. last fetched gallery) so UI doesn’t go blank if connection briefly lost.  Use `AsyncStorage` for tokens and possibly for user settings.  

- **Code Samples:** The expo docs show how to play remote audio:
  ```js
  import { Audio } from 'expo-av';
  const sound = new Audio.Sound();
  await sound.loadAsync({ uri: 'https://<pi-ip>/api/v1/music/123/stream' });
  await sound.playAsync();
  ```
  We enable `downloadFirst: false` so it streams.  

- **React Navigation:** Configure stack and tab navigators.  E.g.  
  ```js
  const Tab = createBottomTabNavigator();
  function MainTabs() {
    return (
      <Tab.Navigator>
        <Tab.Screen name="Gallery" component={GalleryScreen}/>
        <Tab.Screen name="Albums" component={AlbumsScreen}/>
        <Tab.Screen name="Documents" component={DocumentsScreen}/>
        <Tab.Screen name="Music" component={MusicScreen}/>
        <Tab.Screen name="Settings" component={SettingsScreen}/>
      </Tab.Navigator>
    );
  }
  ```
  Use **React Navigation** to manage screen transitions and headers.  

# 11. Communication Protocols  
- **REST (HTTP+JSON):** All CRUD and commands use REST endpoints as above.  JSON is used for all request/response bodies.  Use standard HTTP verbs and status codes.  For file downloads (e.g. images, documents, audio), use direct endpoints that stream binary data (possibly with Range support for media).  
- **Authentication:** Include JWT or session token in `Authorization: Bearer <token>` header on all requests.  Protect endpoints with middleware that checks token validity.  
- **WebSocket (optional):** For real-time backup progress or notifications (e.g. “Backup started” or “New photo added by another user”), we can open a WebSocket or SSE channel.  For example, `/ws` could send JSON events like `{event:"backup_progress", completed:34, total:127}`.  The app listens and updates the UI.  (Citing sources: WebSockets allow real-time bi-directional updates.)  If not implementing now, we fall back to polling `backup/status`.  

# 12. Background Workers & Tuning  
The Pi Zero 2 W is resource-limited (512 MB RAM, modest CPU).  We must limit concurrency:  
- **Backup Worker:** A pool of 1–2 Goroutines copying files.  I/O is SD-bound, so maybe one at a time.  After each copy, offload checksum to background if large (or do in chunks).  
- **Thumbnail Worker:** Generate image thumbnails via a Go imaging library (or call `convert`/`ffmpeg`).  Too heavy for Pi?  We might queue at very low priority, or do them on demand when user browses.  Perhaps generate only lightweight JPEGs (200px) using `github.com/disintegration/imaging`.  Videos: extract frame with `ffmpeg` (this requires ffmpeg on Pi; it might be slow).  Possibly skip video thumbnails in V1 or do them in the lowest priority.  
- **Metadata Worker:** On upload of a photo/video/song, extract EXIF/ID3 in a worker.  Use libraries like `github.com/rwcarlsen/goexif/exif` (for images) and `github.com/dhowden/tag` (for audio).  Store needed data (GPS coords for map, song metadata).  
- **Scheduler:** A ticker or cron job (time.Ticker) triggers the scanning worker every *N* minutes.  If a scan is still running, either skip or queue the next.  Use a channel or mutex to avoid overlapping.  
- **Memory:** Use streaming I/O (not read entire file into memory).  Use `io.Copy` for file copy.  For checksums, use `hash.Hash` with `io.TeeReader`.  Avoid loading big files fully.  
- **Monitoring:** If Pi gets too busy (e.g. CPU usage > 80%), optionally pause heavy tasks (like thumbnail generation) until load drops.  Monitor `/proc/stat` for CPU and `/proc/meminfo` for memory.  
- **Logging:** Write concise logs (rotate via logrotate or keep small).  Log errors to `logs/backup.log` and `logs/server.log`.  

# 13. Thumbnail & Video Processing Strategy  
- **Image Thumbnails:** On photo upload, generate a thumbnail (e.g. 200px) and a medium preview (e.g. 1080px) using an image library or `imagemagick`.  Store under `/photos/thumbs/<id>.jpg`.  Keep aspect ratio.  Use a lightweight lib (e.g. go’s `image/*` and `imaging`).  If too slow, consider using a lower-quality setting.  
- **Video Preview:** For video, we want a thumbnail (e.g. first frame).  Pi Zero may struggle with ffmpeg.  Options:
  - **Skip** in MVP (just show generic icon for videos).
  - **On device**: compile ffmpeg (arm) and run e.g. `ffmpeg -i file.mp4 -ss 00:00:05 -vframes 1 out.jpg`.  Very slow on Pi Zero.  
  - **External**: Use a cloud/web service (not ideal offline).  
  Likely, implement it with `ffmpeg` but only if CPU can handle it, or do it on demand (when user opens gallery, generate missing thumbs in background).  Mark video files as “thumb pending” in DB and do one at a time.  

- **Transcoding:** We will not transcode videos for playback; the app will stream original.  If format unsupported (unlikely for MP4), the app (via OS) could try to play or skip.  

- **Audio Thumbnails (Album Art):** Read ID3 “picture” metadata (common in MP3) and store it (as a small image).  If song has no artwork, use default icon.  Display album art in music UI.  

# 14. Music Streaming  
- **Storage:** Music files (e.g. MP3/AAC) stored under `/music/`.  Metadata (title/artist/etc) in DB via ID3 parsing.  
- **Streaming API:** `GET /api/v1/music/{id}/stream` reads from disk and writes to HTTP response.  Use Go’s `http.ServeContent` or manually handle `Range` headers.  Set header `Accept-Ranges: bytes`.  This allows the app to seek in the stream.  
- **Playback Controls:** The mobile player UI calls play/pause, next/prev by controlling `Audio.Sound` in React Native.  Since we send `Content-Range`, seeking is smooth.  
- **Concurrency:** Multiple users could stream simultaneously.  The Pi’s network/Wi-Fi is limited, so maybe only one stream at a time (admin can configure max streams).  
- **APIs:** Also provide `GET /api/v1/music/:id` for metadata and artwork.  Playlists are just ordered lists of song IDs.  

# 15. Security  
- **Auth & Passwords:** Store only salted/hashed passwords (bcrypt or Argon2).  We can use Go’s `golang.org/x/crypto/bcrypt` for hashing.  Never store plaintext.  On login, compare hashes.  
- **Authorization:** Every request (except register/login) requires a valid token.  Check user’s role for protected actions (e.g. only admin can create users or change backup settings).  
- **HTTPS:** Ideally serve the API over HTTPS even on LAN, to protect credentials.  We can use a self-signed certificate or let the user supply one in config.  (Not strictly needed for initial dev, but strongly recommended if used outside home.)  
- **Path Traversal:** Never trust client-sent file paths.  The server should use only IDs and map them to safe disk paths.  E.g. never do `Delete /api/v1/media?path=../../etc`.  Only accept IDs or file names sanitized by the DB.  The file storage module should check that resolved paths lie within our data root (e.g. using `filepath.Clean` and verifying prefix).  
- **Injection/XSS:** Sanitize any HTML (if we have a web UI). For the API, avoid SQL injection by using parameterized queries or an ORM.  
- **Encryption at Rest:** For extra security, support optional **LUKS/dm-crypt** encryption of the data SD(s).  LUKS encrypts block devices with AES (see Red Hat Sec. 3.1.3).  The Pi would ask for a passphrase on boot (user enters via attached display/keyboard) or store key in TPM (if available).  This protects data if cards are stolen.  (Note: Once unlocked on boot, data is accessible until shutdown.)  
- **Backup Integrity:** Use checksums (SHA-256) to ensure files aren’t corrupted on transfer/storage.  Re-verify checksums periodically (e.g. a monthly scrub job) if using Btrfs or implement hash checks on read.  
- **Rate Limiting:** To prevent abuse, rate-limit login attempts.  Lock out after 5 failed tries (in DB).  
- **CORS/CSRF:** If we allow browser access to API, configure CORS or require tokens to prevent cross-site misuse.  

# 16. Storage Monitoring & Thresholds  
Continuously monitor free space on each data device (`statfs` or `df -h`).  Keep these values in memory or DB.  Define thresholds (configurable): e.g. warn at 80% and 90% usage.  On surpassing thresholds:
- Send alerts to admin (on UI, or via email/webhook).
- Optionally **pause backups** at critical (>95%) to avoid overwriting or corruption.  
Show storage usage in Settings (pie chart or textual “Used 320 GB / 500 GB (64%)”).  Also monitor / (system SD) though that’s usually small (keep logs small).  

# 17. Multi‑SD Redundancy Strategies (Table)  
We compare ways to use multiple SD cards for reliability. Assume **N ≥ 2**. (For N=1, skip.)  

| Strategy   | Description                               | Pros                               | Cons                               | CPU/IO Overhead   | Storage Overhead | Complexity    |
|------------|-------------------------------------------|------------------------------------|------------------------------------|-------------------|------------------|---------------|
| **RAID1 (Mirror)**      | Write identical data to 2 (or more) cards. If one fails, use the other. | Simple fail-safe; data safe on one card.  No rebuild needed on read. | Wastes 50% space (mirror copy).  Write speed ≈ one card (plus overhead). | Low CPU (just write twice). | 1x (100% duplicate). | Medium (use mdadm or Btrfs). |
| **JBOD (Span)**        | Concatenate disks. Fill one, then next (linear volume). | Uses full total capacity.  Simpler on writes (no parity). | No redundancy: if any card fails, the whole array is lost. | None.          | 0% (no overhead, but no safety).  | Low (just format as LVM/Span). |
| **RAID0 (Stripe)**     | Split data across 2+ cards (blocks alternate). | Max write/read speed (parallel).  Full capacity used. | No redundancy: one fail loses data.  Complex if cards differ. | Some (striping logic). | 0% overhead, but risky. | High (mdadm striping). |
| **RAID10 (Mirror+Stripe)** | Stripe two mirrored sets (N≥4). | Speeds of RAID0 + redundancy of RAID1. | Requires ≥4 cards.  Complex to rebuild. | High (parity+mirror). | 50% space (like RAID1). | High (mdadm + planning). |
| **RAID5/6 (Parity)**  | Data+parity distributed (RAID5:N-1; RAID6:N-2). | More efficient than mirror (1-2 cards for parity, rest for data). | Requires ≥3 or ≥4 cards.  Write performance hits parity calc (CPU).  Complex rebuild. | High (SHA/CRC parity). | 1/N or 2/N overhead. | High (mdadm). |
| **Btrfs RAID1/10/5**   | Filesystem-level RAID (e.g. `mkfs.btrfs -d raid1 -m raid1`). | Integrates with one FS.  Checksums on data.  Can add devices dynamically. | Btrfs overhead and some instability on older kernels (modern Pi OS is fine).  RAID5 is labeled unstable in Btrfs (avoid). | Moderate (COW, checksums). | Like equivalent RAID. | Medium-high (requires btrfs-tools). |
| **LVM Mirror**        | Use LVM mirrored logical volume. | Works on ext4, less CPU than RAID5. | Still 50% overhead.  More complex than simple ext4. | Moderate (on write). | 100% (two copies). | Medium (LVM setup). |
| **Software Copy**     | On each write, manually copy file to all cards. | Flexible, even with unequal sizes.  If one write fails, others are unaffected. | Very slow (N× writes).  Must handle partial failure. | Very high (N writes). | (Same as mirror) 100%. | Custom code needed. |
| **Erasure Code**     | Use libraries (e.g. ZFS RAIDZ or Ceph) to store data + parity blocks across N devices. | Can tolerate multiple failures with less overhead than mirrors. | Extremely CPU-heavy.  Likely infeasible on Pi Zero. | Very high (complex math). | 1/N to 2/N overhead (like RAID). | Very high (not typical on Pi). |

*Notes:* The simplest **RAID1 (mirror)** is often the best starting point.  Btrfs RAID1 can be created on ≥2 devices with one command.  For 3+ cards, Btrfs “raid1” makes a two-way mirror across all drives (not true triple mirror, but each block on two disks).  LVM or mdadm RAID work with 2+ as well.  We will likely implement RAID1 or Btrfs for redundancy and document the procedure to add/remove disks safely.

# 18. Testing Strategy  
- **Unit Tests:** Write Go unit tests for all business logic (e.g. file hashing, DB access, backup decision).  Use `go test`.  For JS, use Jest for React components and utils.  
- **Integration Tests:** Test key API endpoints (login, file upload/download) with a test database.  Possibly use `httptest` in Go.  
- **End-to-End:** Set up a test Pi image and run the full system.  Use an Android emulator or real device to run the Expo app (with test data) and backup to the Pi.  Verify file integrity, UI flows, etc.  
- **Load Tests:** Simulate large number of files (10k+ photos) to benchmark scan and backup speed.  Simulate concurrent playback (2–3 streams).  
- **Failure Tests:** Pull power during backup, remove SD mid-copy, then reboot: the system should resume correctly (no data corruption, no infinite loop).  Remove user or reset DB and test first-user-register.  
- **Security Tests:** Attempt path traversal or SQL injection on API endpoints.  Confirm unauthorized actions are blocked.  
- **Cross-Platform:** Test on Android and iOS for expo (media picker differences).  For iOS, note that file system access is sandboxed more tightly.  

# 19. Deployment to Pi (Images, OTA)  
- **OS Image:** We’ll provide a Raspberry Pi OS (64-bit) image with the BitBites software pre-installed, or a script to set it up.  The `deliverables` will include a shell script (`install.sh`) that:
  - Updates system (`apt-get update && upgrade`).
  - Installs Go runtime (if needed) or copies the Go binary.
  - Installs `btrfs-progs`, `mdadm`, `ffmpeg` (for video thumbs), and sets up systemd service.  
  - Places `bitbites-server` binary in `/usr/local/bin`.
  - Configures `/etc/fstab` with placeholder (user to edit for their UUIDs).
  - Sets up a systemd service `bitbites.service` to start on boot (`ExecStart=/usr/local/bin/bitbites-server --config /etc/bitbites/config.yaml`).
  - Exposes an update script (e.g. `bitbites-update.sh`) that pulls latest code/binary from a GitHub repo or package repository.  
- **Cross-Compilation:** Go easily cross-compiles.  In CI or local, build Linux/ARMv7 binary:  
  ```
  GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -o bitbites-server ./cmd/bitbites-server
  ```  
  Alternatively, build on the Pi itself (`go build`) if speed allows.  
- **Expo App Build:** For the mobile app, use `expo build:android` (creating an APK or AAB).  Provide instructions to install on device (via Play Store or QR code).  For web, compile with `expo-web`.  
- **Configuration:** Provide a sample `config.yaml` (for ports, initial backup path, thresholds, email settings).  Document which fields to change.  
- **OTA/Update Mechanism:** For system updates, simple method: if the app is running, allow an API call or CLI command to perform `git pull` and `systemctl restart bitbites`.  For Pi OS updates, suggest the user run `sudo apt update`.  For app updates, rely on standard Play Store/update or Expo OTA (JS updates).  

Example deployment commands (to include in docs):  
```bash
# On Pi (initial setup)
sudo mkdir /etc/bitbites
sudo cp config.example.yaml /etc/bitbites/config.yaml    # edit as needed
sudo cp bitbites-server /usr/local/bin/
sudo systemctl enable bitbites
sudo systemctl start bitbites

# Building Go backend for Pi (on x64 machine)
GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -o bitbites-server ./cmd/bitbites-server
```

# 20. Performance & Power/Failure Protections  
- **Filesystem:** Use ext4 or Btrfs with journaling to protect against corruption (both journal-only metadata by default).  Use `fsync` after critical writes (e.g. after moving a file into place).  
- **Atomic Operations:** Write files to a temp name, then `os.Rename` to final name.  Only after fully written and verified do we commit in DB (in same transaction ideally).  This avoids half-copied files.  
- **Graceful Shutdown:** Handle SIGINT/SIGTERM by finishing current copy or marking it aborted.  Use `defer` or context to close files cleanly.  
- **Watchdogs:** The Pi Zero 2 lacks a hardware watchdog, but we can rely on the OS init (systemd) to restart if the service crashes.  We should catch panics in Go.  
- **Power Loss:** Assume frequent (as device is portable).  SQLite in WAL mode with `PRAGMA synchronous=FULL` mitigates DB corruption.  OS-level: enable overlayfs only if needed (but likely not).  Use read-only for system partition? Possibly make `/` read-only to avoid SD wear, mounting data separately.  
- **SD Wear:** SD cards wear out. We should minimize writes (no unnecessary logging, avoid rewriting big files).  Users should be advised to use high-endurance cards.  
- **Monitoring Health:** (Future) Could check `smartctl` (if USB drives) or just rely on error detection (if MD degrade).  

# 21. MVP Phases & Timeline  
We propose an incremental development plan. Below is a sample timeline (Gantt) from design to release.  

```mermaid
gantt
    title BitBites Development Timeline
    dateFormat  YYYY-MM-DD
    section Phase 1: Foundation
    Prepare Pi Environment        :done, 2025-09-01, 2w
    Define Database Schema       :done, 2025-09-15, 1w
    Initial Go Project Setup     :done, 2025-09-22, 2w
    Core Models & Migrations     :done, 2025-10-06, 1w
    section Phase 2: Authentication
    Auth/Register/Login APIs     :active, 2025-10-13, 2w
    Admin/User Management UI     :2025-10-27, 2w
    section Phase 3: File Engine
    File Upload API & Storage    :2025-11-10, 3w
    Expo App Login/Logout        :2025-11-10, 2w
    Basic Gallery View           :2025-11-24, 2w
    section Phase 4: Backup Engine
    Directory Scan & Scheduler   :2025-12-08, 3w
    File Compare + Hashing       :2025-12-29, 2w
    Copy & Verify Workflow       :2026-01-12, 2w
    Resume/Status Tracking       :2026-01-26, 1w
    section Phase 5: Media Processing
    Photo Thumbnail Generation   :2026-02-02, 2w
    Video Thumbnail (optional)   :2026-02-16, 2w
    EXIF/GPS Map Integration     :2026-03-02, 2w
    section Phase 6: Documents
    Documents Upload & Folders   :2026-03-16, 2w
    Tagging & Search            :2026-03-30, 2w
    section Phase 7: Music
    Song Upload & Metadata       :2026-04-13, 2w
    Playlist UI & Storage        :2026-04-27, 2w
    Audio Streaming API         :2026-05-11, 2w
    section Phase 8: Polish & Deploy
    UI Refinements/UX           :2026-05-25, 3w
    Security Audit & Fixes      :2026-06-15, 2w
    Testing & Bugfixing         :2026-06-29, 2w
    Documentation & Deliverables:2026-07-13, 2w
    Release Beta V1              :2026-07-27, 1d
```

Each phase builds upon the last, with continuous integration and code review.  Adjust dates as needed.  

# 22. Risks & Mitigations  
- **Performance Bottleneck:** Pi Zero 2’s CPU is limited.  *Mitigation:* Keep CPU-heavy tasks off critical path; limit concurrency; test profiling.  Optionally upgrade to Pi 4 if needed.  
- **Storage Failures:** SD cards can corrupt.  *Mitigation:* Use RAID1/mirroring; journaling; ask user for quality cards.  
- **Data Loss:** Power cuts may corrupt DB or files.  *Mitigation:* Use WAL journaling; atomic writes; resume logic; allow manual resync.  
- **Mobile Background Limitations:** Android/iOS may kill background tasks.  *Mitigation:* Encourage user to open app periodically; use OS-specific background fetch; implement manual sync button.  
- **Security Breach:** If device is accessible on network.  *Mitigation:* Require strong admin password; optional firewall; only local access by default.  
- **Complexity of Multi-SD Setup:** Users may find RAID setup hard.  *Mitigation:* Provide scripts and clear docs.  Possibly ship a pre-made Btrfs array or automated setup on first boot.  

# 23. Deliverables (Downloadable Artifacts)  
- **Code Repository (zip):** Contains Go backend (`cmd/`, `internal/`, `api/`), React Native app (`src/`, `package.json`, etc.), and docs.  
- **Config Files:** Sample `config.yaml` (for ports, directories, thresholds) and environment scripts.  
- **Scripts:**  
  - `install.sh`: Installs dependencies on Raspberry Pi and sets up the service.  
  - `update.sh`: Fetches latest version from repository and restarts service.  
  - `backup-init.sh`: Initializes data SD(s) (format, create RAID or Btrfs, mount setup).  
- **Sample Data:** A set of sample photos, documents, and songs (small) in a structured folder, for testing.  
- **Deployment Guide:** Step-by-step instructions (PDF/Markdown) for flashing Pi image, installing software, configuring network, and initial run.  
- **User Guide:** Brief user manual for the mobile app (how to connect, initiate backups, create albums, etc.).  
- **Architecture Diagrams:** The ER diagram and any flowcharts (as images or included in docs).  

Each artifact will be versioned and dated.  For example:  
```
BitBites-v1.0-code.zip
BitBites-v1.0-config-sample.yaml
BitBites-v1.0-install.sh
BitBites-v1.0-backup-init.sh
BitBites-v1.0-sample-data.zip
BitBites-v1.0-deploy-guide.pdf
```

# 24. References  
- Raspberry Pi official docs (mounting drives via UUID).  
- Btrfs documentation (RAID1 on Pi).  
- React Navigation docs (navigation setup).  
- Expo FileSystem docs (accessing mobile files).  
- Expo Audio guide (playing remote audio).  
- MDN HTTP Range (Accept-Ranges for streaming).  
- RedHat Security Guide (LUKS encryption overview).  

