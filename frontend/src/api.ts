import { Platform } from "react-native";

export type AuthUser = {
  id: number;
  username: string;
  isAdmin: boolean;
  storageQuotaMB: number;
  createdAt: string;
};

export type UserUpdate = {
  username?: string;
  password?: string;
  isAdmin?: boolean;
  storageQuotaMB?: number;
};

export type ResetDataResult = {
  reset: boolean;
  filesRemoved: number;
  message: string;
};

export type BackedUpFile = {
  id: number;
  userId: number;
  name: string;
  contentType: string;
  size: number;
  sha256: string;
  folderId?: number | null;
  createdAt: string;
  title?: string | null;
  artist?: string | null;
  album?: string | null;
  genre?: string | null;
  durationSeconds?: number | null;
  hasArtwork?: boolean;
  favorite?: boolean;
  lat?: number | null;
  lon?: number | null;
};

export type DeviceStatus = {
  cpu: number;
  memoryUsed: number;
  memoryTotal: number;
  drives: {
    id: number;
    path: string;
    online: boolean;
    total: number;
    free: number;
    used: number;
    usedRatio: number;
  }[];
  warnPercent: number;
  criticalPercent: number;
};

export type Folder = {
  id: number;
  userId: number;
  parentId: number | null;
  name: string;
};

export type FileHashResult = {
  file: BackedUpFile;
  verified: boolean;
  copies: CopyStatus[];
};

export type CopyStatus = {
  driveId: number;
  status: "verified" | "corrupt" | "missing" | "pending" | "verifying";
  verifiedAt?: string | null;
};

export type ProtectionSummary = {
  mode: string;
  policy: string;
  copiesRequired: number;
  totalFiles: number;
  protectedFiles: number;
  degradedFiles: number;
  unprotectedFiles: number;
  unprotectedBytes: number;
  /** verified-copy count -> number of files with that many verified copies. */
  copiesVerified: Record<string, number>;
  status: "protected" | "attention" | "action_required";
  lastVerification?: string | null;
};

export type Playlist = {
  id: number;
  userId: number;
  name: string;
  trackCount: number;
  createdAt: string;
};

export type PlaylistTrack = BackedUpFile & {
  position: number;
};

export type PlaylistDetail = {
  playlist: Playlist;
  tracks: PlaylistTrack[];
};

export type Album = {
  id: number;
  userId: number;
  name: string;
  photoCount: number;
  coverFileId: number;
  createdAt: string;
};

export type AlbumPhoto = BackedUpFile & {
  position: number;
};

export type AlbumDetail = {
  album: Album;
  photos: AlbumPhoto[];
};

export type Drive = {
  id: number;
  path: string;
  online: boolean;
};

export type DrivesResult = {
  mode: string;
  drives: Drive[];
};

export type BackupItem = {
  id: number;
  name: string;
  size: number;
  fileId?: number;
  status: string;
  error?: string;
  createdAt: string;
  updatedAt: string;
};

export type BackupJob = {
  id: number;
  userId: number;
  name: string;
  status: string;
  createdAt: string;
  startedAt?: string;
  finishedAt?: string;
  counts: {
    total: number;
    pending: number;
    processing: number;
    completed: number;
    failed: number;
  };
};

export type BackupJobWithItems = {
  job: BackupJob;
  items: BackupItem[];
};

declare const process: {
  env: {
    EXPO_PUBLIC_API_URL?: string;
  };
};

type AuthResponse = {
  token: string;
  user: AuthUser;
};

const API_URL = process.env.EXPO_PUBLIC_API_URL ?? "http://localhost:8080";

async function request<T>(
  path: string,
  options: RequestInit = {},
  token?: string | null
): Promise<T> {
  const headers = new Headers(options.headers);
  headers.set("Content-Type", "application/json");
  if (token) {
    headers.set("Authorization", `Bearer ${token}`);
  }

  const response = await fetch(`${API_URL}${path}`, {
    ...options,
    headers
  });

  if (response.status === 204) {
    return undefined as T;
  }

  const payload = await response.json();
  if (!response.ok) {
    throw new Error(payload.error ?? "Request failed");
  }
  return payload as T;
}

export async function getBootstrapState() {
  return request<{ needsAdmin: boolean }>("/api/auth/bootstrap");
}

export async function register(username: string, password: string, token?: string | null) {
  return request<{ user: AuthUser }>(
    "/api/auth/register",
    {
      method: "POST",
      body: JSON.stringify({ username, password })
    },
    token
  );
}

export async function login(username: string, password: string) {
  return request<AuthResponse>("/api/auth/login", {
    method: "POST",
    body: JSON.stringify({ username, password })
  });
}

export async function me(token: string) {
  return request<{ user: AuthUser }>("/api/auth/me", {}, token);
}

export async function logout(token: string) {
  return request<void>("/api/auth/logout", { method: "POST" }, token);
}

export async function listUsers(token: string) {
  return request<{ users: AuthUser[] }>("/api/admin/users", {}, token);
}

export async function deleteUser(token: string, id: number) {
  return request<void>(`/api/admin/users/${id}`, { method: "DELETE" }, token);
}

export async function updateUser(token: string, id: number, update: UserUpdate) {
  return request<{ user: AuthUser }>(
    `/api/admin/users/${id}`,
    {
      method: "PATCH",
      body: JSON.stringify(update)
    },
    token
  );
}

export async function resetUserData(token: string, id: number) {
  return request<ResetDataResult>(`/api/admin/users/${id}/reset-data`, { method: "POST" }, token);
}

export async function listFiles(token: string) {
  // The list also carries each file's tags ({ [fileId]: string[] }) so the
  // UI can show and filter them without a request per file.
  return request<{ files: BackedUpFile[]; tags?: Record<number, string[]> }>("/api/files", {}, token);
}

export async function uploadFile(
  token: string,
  file: { uri: string; name: string; mimeType: string; file?: File },
  expectedSize?: number
) {
  const formData = new FormData();
  if (Platform.OS === "web") {
    // On web, FormData cannot stream a {uri, name, type} object the way it can
    // on native — the browser would stringify it and the server would store a
    // few bytes of garbage instead of the photo. Append a real File/Blob.
    const pickedFile = file.file;
    if (pickedFile) {
      formData.append("file", pickedFile, file.name);
    } else {
      const response = await fetch(file.uri);
      const blob = await response.blob();
      formData.append("file", new File([blob], file.name, { type: file.mimeType }));
    }
  } else {
    formData.append("file", {
      uri: file.uri,
      name: file.name,
      type: file.mimeType
    } as unknown as Blob);
  }

  const response = await fetch(`${API_URL}/api/files`, {
    method: "POST",
    headers: {
      Authorization: `Bearer ${token}`
    },
    body: formData
  });

  const payload = await response.json();
  if (!response.ok) {
    throw new Error(payload.error ?? "Upload failed");
  }

  const created = payload as { file: BackedUpFile };
  // Verify the bytes actually made it: the server stores exactly what was sent.
  if (created.file.size <= 0) {
    throw new Error(
      "Upload failed: the server stored an empty file, so no photo data was transferred."
    );
  }
  if (typeof expectedSize === "number" && expectedSize > 0 && created.file.size !== expectedSize) {
    throw new Error(
      `Upload verification failed: sent ${expectedSize} bytes but the server stored ${created.file.size}. ` +
        "The photo may not have been transferred correctly."
    );
  }
  return created;
}

export async function getFileHash(token: string, id: number) {
  return request<FileHashResult>(`/api/files/${id}/hash`, {}, token);
}

export async function listFolders(token: string) {
  return request<{ folders: Folder[] }>("/api/folders", {}, token);
}

export async function createFolder(token: string, name: string, parentId?: number | null) {
  return request<{ folder: Folder }>(
    "/api/folders",
    {
      method: "POST",
      body: JSON.stringify({ name, parentId: parentId ?? null })
    },
    token
  );
}

export async function deleteFolder(token: string, id: number) {
  return request<void>(`/api/folders/${id}`, { method: "DELETE" }, token);
}

export async function renameFolder(token: string, id: number, name: string) {
  return request<{ folder: Folder }>(
    `/api/folders/${id}`,
    {
      method: "PATCH",
      body: JSON.stringify({ name })
    },
    token
  );
}

export async function moveFile(token: string, id: number, folderId?: number | null) {
  return request<{ file: BackedUpFile }>(
    `/api/files/${id}`,
    {
      method: "PATCH",
      body: JSON.stringify({ folderId: folderId ?? null })
    },
    token
  );
}

export async function deleteFile(token: string, id: number) {
  return request<void>(`/api/files/${id}`, { method: "DELETE" }, token);
}

export async function renameFile(token: string, id: number, name: string) {
  return request<{ file: BackedUpFile }>(
    `/api/files/${id}`,
    {
      method: "PATCH",
      body: JSON.stringify({ name })
    },
    token
  );
}

export async function setFavorite(token: string, id: number, favorite: boolean) {
  return request<{ file: BackedUpFile }>(
    `/api/files/${id}/favorite`,
    {
      method: "PUT",
      body: JSON.stringify({ favorite })
    },
    token
  );
}

export async function listPlaylists(token: string) {
  return request<{ playlists: Playlist[] }>("/api/playlists", {}, token);
}

export async function createPlaylist(token: string, name: string) {
  return request<{ playlist: Playlist }>(
    "/api/playlists",
    {
      method: "POST",
      body: JSON.stringify({ name })
    },
    token
  );
}

export async function getPlaylist(token: string, id: number) {
  return request<PlaylistDetail>(`/api/playlists/${id}`, {}, token);
}

export async function renamePlaylist(token: string, id: number, name: string) {
  return request<{ playlist: Playlist }>(
    `/api/playlists/${id}`,
    {
      method: "PATCH",
      body: JSON.stringify({ name })
    },
    token
  );
}

export async function deletePlaylist(token: string, id: number) {
  return request<void>(`/api/playlists/${id}`, { method: "DELETE" }, token);
}

export async function addPlaylistFile(token: string, playlistId: number, fileId: number) {
  return request<PlaylistDetail>(
    `/api/playlists/${playlistId}/files`,
    {
      method: "POST",
      body: JSON.stringify({ fileId })
    },
    token
  );
}

export async function removePlaylistFile(token: string, playlistId: number, fileId: number) {
  return request<PlaylistDetail>(`/api/playlists/${playlistId}/files/${fileId}`, { method: "DELETE" }, token);
}

export async function reorderPlaylist(token: string, playlistId: number, fileIds: number[]) {
  return request<PlaylistDetail>(
    `/api/playlists/${playlistId}/order`,
    {
      method: "PUT",
      body: JSON.stringify({ fileIds })
    },
    token
  );
}

export async function listAlbums(token: string) {
  return request<{ albums: Album[] }>("/api/albums", {}, token);
}

export async function createAlbum(token: string, name: string) {
  return request<{ album: Album }>(
    "/api/albums",
    {
      method: "POST",
      body: JSON.stringify({ name })
    },
    token
  );
}

export async function getAlbum(token: string, id: number) {
  return request<AlbumDetail>(`/api/albums/${id}`, {}, token);
}

export async function renameAlbum(token: string, id: number, name: string) {
  return request<{ album: Album }>(
    `/api/albums/${id}`,
    {
      method: "PATCH",
      body: JSON.stringify({ name })
    },
    token
  );
}

export async function deleteAlbum(token: string, id: number) {
  return request<void>(`/api/albums/${id}`, { method: "DELETE" }, token);
}

export async function addAlbumPhoto(token: string, albumId: number, fileId: number) {
  return request<AlbumDetail>(
    `/api/albums/${albumId}/photos`,
    {
      method: "POST",
      body: JSON.stringify({ fileId })
    },
    token
  );
}

export async function removeAlbumPhoto(token: string, albumId: number, fileId: number) {
  return request<AlbumDetail>(`/api/albums/${albumId}/photos/${fileId}`, { method: "DELETE" }, token);
}

export async function getDrives(token: string) {
  return request<DrivesResult>("/api/drives", {}, token);
}

export async function setDriveMode(token: string, mode: string) {
  return request<DrivesResult>(
    "/api/drives/mode",
    {
      method: "PUT",
      body: JSON.stringify({ mode })
    },
    token
  );
}

export async function getDeviceStatus(token: string) {
  return request<{ device: DeviceStatus }>("/api/device", {}, token);
}

export async function getProtection(token: string) {
  return request<{ protection: ProtectionSummary }>("/api/device/protection", {}, token);
}

// verifyAllCopies queues a full integrity re-check of every file copy. The
// background worker performs the hashing; existing statuses are preserved
// until each file is re-verified.
export async function verifyAllCopies(token: string) {
  return request<{ protection: ProtectionSummary }>(
    "/api/device/verify",
    { method: "POST" },
    token
  );
}

export async function getStorageSettings(token: string) {
  return request<{ warnPercent: number; criticalPercent: number }>("/api/settings", {}, token);
}

export async function setStorageSettings(
  token: string,
  settings: { warnPercent?: number; criticalPercent?: number }
) {
  return request<{ warnPercent: number; criticalPercent: number }>(
    "/api/settings",
    {
      method: "PUT",
      body: JSON.stringify(settings)
    },
    token
  );
}

export async function listTags(token: string) {
  return request<{ tags: string[] }>("/api/tags", {}, token);
}

export async function addFileTag(token: string, fileId: number, name: string) {
  return request<{ tags: string[] }>(
    `/api/files/${fileId}/tags`,
    {
      method: "POST",
      body: JSON.stringify({ name })
    },
    token
  );
}

export async function removeFileTag(token: string, fileId: number, name: string) {
  return request<{ tags: string[] }>(`/api/files/${fileId}/tags/${name}`, { method: "DELETE" }, token);
}

export async function getBackupsPaused(token: string) {
  return request<{ paused: boolean }>("/api/backups/paused", {}, token);
}

export async function setBackupsPaused(token: string, paused: boolean) {
  return request<{ paused: boolean }>(
    `/api/backups/${paused ? "pause" : "resume"}`,
    { method: "POST" },
    token
  );
}

export async function listBackups(token: string) {
  return request<{ jobs: BackupJob[] }>("/api/backups", {}, token);
}

export async function getBackup(token: string, id: number) {
  return request<BackupJobWithItems>(`/api/backups/${id}`, {}, token);
}

export async function createBackup(token: string, name: string, items: { name: string; size: number; fileId?: number }[]) {
  return request<BackupJobWithItems>(
    "/api/backups",
    {
      method: "POST",
      body: JSON.stringify({ name, items })
    },
    token
  );
}

export function fileContentUrl(id: number) {
  return `${API_URL}/api/files/${id}/content`;
}

export function fileThumbnailUrl(id: number) {
  return `${API_URL}/api/files/${id}/thumbnail`;
}

export function fileArtworkUrl(id: number) {
  return `${API_URL}/api/files/${id}/artwork`;
}
