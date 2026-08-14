import AsyncStorage from "@react-native-async-storage/async-storage";

// Uploaded-photo tracking. The URI of every photo that made it to the server
// is persisted so the sync scheduler can tell "not yet backed up" apart from
// "already backed up" across app restarts.
const UPLOADED_KEY = "bitbites.uploadedPhotos";
const SETTINGS_KEY = "bitbites.syncSettings";

export type SyncSettings = {
  enabled: boolean;
  // How often a sync window starts, and how long each window runs.
  intervalMinutes: number;
  durationMinutes: number;
};

export const DEFAULT_SYNC_SETTINGS: SyncSettings = {
  enabled: false,
  intervalMinutes: 60,
  durationMinutes: 10
};

export function loadUploadedUris(): Promise<string[]> {
  return AsyncStorage.getItem(UPLOADED_KEY).then((raw) => {
    if (!raw) {
      return [];
    }
    try {
      const parsed = JSON.parse(raw);
      return Array.isArray(parsed) ? parsed.filter((v): v is string => typeof v === "string") : [];
    } catch {
      return [];
    }
  });
}

export async function markUploaded(uri: string) {
  const current = await loadUploadedUris();
  if (current.includes(uri)) {
    return;
  }
  const next = [...current, uri];
  await AsyncStorage.setItem(UPLOADED_KEY, JSON.stringify(next));
}

export function loadSyncSettings(): Promise<SyncSettings> {
  return AsyncStorage.getItem(SETTINGS_KEY).then((raw) => {
    if (!raw) {
      return DEFAULT_SYNC_SETTINGS;
    }
    try {
      const parsed = JSON.parse(raw);
      return {
        enabled: typeof parsed.enabled === "boolean" ? parsed.enabled : DEFAULT_SYNC_SETTINGS.enabled,
        intervalMinutes:
          typeof parsed.intervalMinutes === "number" && parsed.intervalMinutes > 0
            ? parsed.intervalMinutes
            : DEFAULT_SYNC_SETTINGS.intervalMinutes,
        durationMinutes:
          typeof parsed.durationMinutes === "number" && parsed.durationMinutes > 0
            ? parsed.durationMinutes
            : DEFAULT_SYNC_SETTINGS.durationMinutes
      };
    } catch {
      return DEFAULT_SYNC_SETTINGS;
    }
  });
}

export function saveSyncSettings(settings: SyncSettings) {
  return AsyncStorage.setItem(SETTINGS_KEY, JSON.stringify(settings));
}

// LastSyncStart tracks when a sync window most recently began (epoch ms), so
// the foreground scheduler can decide when the next window is due.
const LAST_SYNC_KEY = "bitbites.lastSyncStart";

export function getLastSyncStart(): Promise<number | null> {
  return AsyncStorage.getItem(LAST_SYNC_KEY).then((raw) =>
    raw === null ? null : Number(raw)
  );
}

export function setLastSyncStart(epochMs: number) {
  return AsyncStorage.setItem(LAST_SYNC_KEY, String(epochMs));
}

// isSyncDue returns true when a new sync window should start: at least
// intervalMinutes have passed since the last window started.
export async function isSyncDue(settings: SyncSettings): Promise<boolean> {
  if (!settings.enabled) {
    return false;
  }
  const last = await getLastSyncStart();
  if (last === null) {
    return true;
  }
  return Date.now() - last >= settings.intervalMinutes * 60 * 1000;
}
