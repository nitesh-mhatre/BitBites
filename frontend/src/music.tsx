import { Ionicons } from "@expo/vector-icons";
import { setAudioModeAsync, useAudioPlayer, useAudioPlayerStatus } from "expo-audio";
import * as DocumentPicker from "expo-document-picker";
import { File, Paths } from "expo-file-system";
import * as Sharing from "expo-sharing";
import { createContext, useContext, useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import {
  ActivityIndicator,
  Alert,
  Image,
  KeyboardAvoidingView,
  Linking,
  Modal,
  PanResponder,
  Platform,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  useWindowDimensions,
  View
} from "react-native";

import {
  AuthUser,
  BackedUpFile,
  Playlist,
  PlaylistDetail,
  PlaylistTrack,
  addPlaylistFile,
  createPlaylist,
  deleteFile,
  deletePlaylist,
  fileArtworkUrl,
  fileContentUrl,
  getPlaylist,
  listFiles,
  listPlaylists,
  removePlaylistFile,
  renameFile,
  renamePlaylist,
  reorderPlaylist,
  setFavorite,
  uploadFile
} from "./api";
import { Theme, useThemeStyles } from "./theme";

type RepeatMode = "off" | "all" | "one";

type PlaylistModalState =
  | { mode: "create" }
  | { mode: "rename"; playlist: Playlist }
  | null;

function isAudio(file: BackedUpFile) {
  return file.contentType.startsWith("audio/");
}

function trackTitle(name: string) {
  return name.replace(/\.[a-zA-Z0-9]+$/, "");
}

// displayTitle prefers the embedded tag title, falling back to the file name.
function displayTitle(file: BackedUpFile) {
  return file.title || trackTitle(file.name);
}

// displaySubtitle renders "Artist — Album" from embedded tags ("" when absent).
function displaySubtitle(file: BackedUpFile) {
  const parts: string[] = [];
  if (file.artist) {
    parts.push(file.artist);
  }
  if (file.album) {
    parts.push(file.album);
  }
  return parts.join(" — ");
}

// formatDuration renders whole seconds as m:ss ("" when unknown).
function formatDuration(seconds?: number | null) {
  if (!seconds || seconds <= 0) {
    return "";
  }
  const minutes = Math.floor(seconds / 60);
  const rest = Math.floor(seconds % 60);
  return `${minutes}:${String(rest).padStart(2, "0")}`;
}

// trackMetaLine joins the tags worth showing in a list row: "Artist — Album ·
// 3:42 · Genre" (only the parts that exist).
function trackMetaLine(file: BackedUpFile) {
  const parts: string[] = [];
  const subtitle = displaySubtitle(file);
  if (subtitle) {
    parts.push(subtitle);
  }
  const duration = formatDuration(file.durationSeconds);
  if (duration) {
    parts.push(duration);
  }
  if (file.genre) {
    parts.push(file.genre);
  }
  return parts.join(" · ");
}

function audioMimeForName(name: string) {
  const lower = name.toLowerCase();
  if (lower.endsWith(".m4a") || lower.endsWith(".mp4")) {
    return "audio/mp4";
  }
  if (lower.endsWith(".wav")) {
    return "audio/wav";
  }
  if (lower.endsWith(".ogg")) {
    return "audio/ogg";
  }
  if (lower.endsWith(".flac")) {
    return "audio/flac";
  }
  if (lower.endsWith(".aac")) {
    return "audio/aac";
  }
  return "audio/mpeg";
}

function formatBytes(bytes: number) {
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  if (bytes < 1024 * 1024 * 1024) {
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(1)} GB`;
}

function formatTime(seconds: number) {
  if (!isFinite(seconds) || seconds < 0) {
    seconds = 0;
  }
  const total = Math.floor(seconds);
  const minutes = Math.floor(total / 60);
  const rest = total % 60;
  return `${minutes}:${String(rest).padStart(2, "0")}`;
}

function formatDate(iso: string) {
  const date = new Date(iso);
  return isNaN(date.getTime()) ? "" : date.toLocaleDateString();
}

// sanitizeFileName keeps a downloaded song's name safe to use as a file name
// on every platform.
function sanitizeFileName(name: string) {
  return name.replace(/[^a-zA-Z0-9._-]/g, "_");
}

function clamp(value: number, min: number, max: number) {
  return Math.min(max, Math.max(min, value));
}

type SongFilter = "all" | "favorites" | "recent";

function isRecentlyAdded(file: BackedUpFile) {
  const age = Date.now() - new Date(file.createdAt).getTime();
  return age <= 7 * 24 * 60 * 60 * 1000;
}

// TrackArtwork renders embedded cover art when the server extracted it, and
// falls back to the placeholder note icon for untagged tracks.
function TrackArtwork({
  file,
  token,
  size = 140
}: {
  file?: BackedUpFile;
  token: string;
  size?: number;
}) {
  const { styles, theme } = useThemeStyles(createStyles);
  const radius = size * 0.125;
  return (
    <View style={[styles.artwork, { width: size, height: size, borderRadius: radius }]}>
      {file?.hasArtwork ? (
        <Image
          resizeMode="cover"
          source={{ uri: `${fileArtworkUrl(file.id)}?token=${encodeURIComponent(token)}` }}
          style={{ width: size, height: size, borderRadius: radius }}
        />
      ) : (
        <Ionicons color={theme.colors.onAccent} name="musical-notes" size={size * 0.4} />
      )}
    </View>
  );
}

// Slider is a lightweight tap-and-drag bar (no slider dependency): the fill
// and knob follow the given value while idle, and during a drag the live
// position is reported via onSliding so the caller can preview it. onSeek is
// called once when the gesture ends.
function Slider({
  value,
  max,
  onSliding,
  onSeek
}: {
  value: number;
  max: number;
  onSliding?: (value: number) => void;
  onSeek: (value: number) => void;
}) {
  const { styles } = useThemeStyles(createStyles);
  const [trackWidth, setTrackWidth] = useState(0);
  const [drag, setDrag] = useState<number | null>(null);
  const dragValueRef = useRef<number | null>(null);
  // The PanResponder is created once, so the values it reads live in refs
  // (kept current every render) instead of the first-render closure.
  const trackWidthRef = useRef(0);
  const handlersRef = useRef({ max, onSliding, onSeek });
  handlersRef.current = { max, onSliding, onSeek };
  trackWidthRef.current = trackWidth;

  function update(locationX: number) {
    const { max: currentMax, onSliding: sliding } = handlersRef.current;
    if (trackWidthRef.current <= 0 || currentMax <= 0) {
      return;
    }
    const next = clamp(locationX / trackWidthRef.current, 0, 1) * currentMax;
    dragValueRef.current = next;
    setDrag(next);
    sliding?.(next);
  }

  function finish() {
    const { onSeek: seek } = handlersRef.current;
    if (dragValueRef.current !== null) {
      seek(dragValueRef.current);
    }
    dragValueRef.current = null;
    setDrag(null);
  }

  const panResponder = useRef(
    PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onMoveShouldSetPanResponder: () => true,
      onPanResponderGrant: (event) => update(event.nativeEvent.locationX),
      onPanResponderMove: (event) => update(event.nativeEvent.locationX),
      onPanResponderRelease: finish,
      onPanResponderTerminate: finish,
      onPanResponderTerminationRequest: () => false
    })
  ).current;

  const fraction = max > 0 ? clamp((drag ?? value) / max, 0, 1) : 0;

  return (
    <View
      {...panResponder.panHandlers}
      onLayout={(event) => setTrackWidth(event.nativeEvent.layout.width)}
      style={styles.sliderTouch}
    >
      <View style={styles.sliderTrack}>
        <View style={[styles.sliderFill, { width: `${fraction * 100}%` }]} />
      </View>
      <View style={[styles.sliderKnob, { left: `${fraction * 100}%` }]} />
    </View>
  );
}

/**
 * MiniPlayer — a tiny floating "now playing" bar shared across tabs.
 *
 * MusicScreen owns the actual AudioPlayer; it publishes the current track and
 * playing state through this context and registers play/pause + next controls
 * so the bar (rendered in the tab shell) can drive playback from any screen.
 */
export type MiniPlayerState = {
  track: BackedUpFile | null;
  playing: boolean;
  queueTitle: string;
};

type MiniPlayerControls = {
  toggle: () => void;
  next: () => void;
};

type MiniPlayerContextValue = {
  state: MiniPlayerState;
  updateState: (state: MiniPlayerState) => void;
  controls: MiniPlayerControls | null;
  setControls: (controls: MiniPlayerControls | null) => void;
};

const MiniPlayerContext = createContext<MiniPlayerContextValue | undefined>(undefined);

export function MiniPlayerProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<MiniPlayerState>({
    track: null,
    playing: false,
    queueTitle: ""
  });
  const [controls, setControls] = useState<MiniPlayerControls | null>(null);
  const value = useMemo<MiniPlayerContextValue>(
    () => ({ state, updateState: setState, controls, setControls }),
    [state, controls]
  );
  return <MiniPlayerContext.Provider value={value}>{children}</MiniPlayerContext.Provider>;
}

/** Access the shared now-playing state and registered player controls. */
export function useMiniPlayer(): MiniPlayerContextValue {
  const context = useContext(MiniPlayerContext);
  if (!context) {
    throw new Error("useMiniPlayer must be used within a MiniPlayerProvider");
  }
  return context;
}

export function MusicScreen({ user, token }: { user: AuthUser; token: string }) {
  const { styles, theme } = useThemeStyles(createStyles);
  const { width } = useWindowDimensions();
  const { updateState, setControls } = useMiniPlayer();

  // Server data.
  const [files, setFiles] = useState<BackedUpFile[]>([]);
  const [playlists, setPlaylists] = useState<Playlist[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [uploading, setUploading] = useState(false);

  // The three side-swappable cards.
  const [cardIndex, setCardIndex] = useState(0);
  const cardsRef = useRef<ScrollView>(null);

  // Playlist detail view (replaces the playlist list inside the card).
  const [openPlaylist, setOpenPlaylist] = useState<PlaylistDetail | null>(null);

  // Player state. The queue is the ordered list of tracks; currentIndex is the
  // track being played (null = nothing loaded).
  const player = useAudioPlayer(null);
  const status = useAudioPlayerStatus(player);
  const [queue, setQueue] = useState<BackedUpFile[]>([]);
  const [queueTitle, setQueueTitle] = useState("");
  const [currentIndex, setCurrentIndex] = useState<number | null>(null);
  const [repeatMode, setRepeatMode] = useState<RepeatMode>("off");
  const [shuffle, setShuffle] = useState(false);
  const [volume, setVolume] = useState(1);

  // Modals.
  const [playlistModal, setPlaylistModal] = useState<PlaylistModalState>(null);
  const [playlistName, setPlaylistName] = useState("");
  const [addTracksOpen, setAddTracksOpen] = useState(false);
  const [addToFile, setAddToFile] = useState<BackedUpFile | null>(null);
  const [reordering, setReordering] = useState(false);
  const [renameTarget, setRenameTarget] = useState<BackedUpFile | null>(null);
  const [renameName, setRenameName] = useState("");
  const [renaming, setRenaming] = useState(false);

  // Play in silent mode / behind other apps when the platform allows it.
  useEffect(() => {
    setAudioModeAsync({
      playsInSilentMode: true,
      shouldPlayInBackground: true,
      interruptionMode: "doNotMix",
      interruptionModeAndroid: "doNotMix"
    }).catch(() => {
      // Web and unsupported platforms simply ignore audio mode.
    });
  }, []);

  // Publish now-playing state to the shared mini player bar.
  useEffect(() => {
    const track = currentIndex !== null ? queue[currentIndex] ?? null : null;
    updateState({ track, playing: status.playing, queueTitle });
  }, [currentIndex, queue, queueTitle, status.playing, updateState]);

  // Register stable control wrappers once; they read the latest callbacks from
  // a ref so the mini player bar can pause/skip from any screen.
  const miniControlsRef = useRef<MiniPlayerControls>({ toggle: () => {}, next: () => {} });
  miniControlsRef.current = { toggle: togglePlay, next };
  useEffect(() => {
    setControls({
      toggle: () => miniControlsRef.current.toggle(),
      next: () => miniControlsRef.current.next()
    });
    return () => setControls(null);
  }, [setControls]);

  useEffect(() => {
    Promise.all([refresh(), loadPlaylistDetail(openPlaylist?.playlist.id)])
      .catch((error) =>
        Alert.alert("Could not load music", error instanceof Error ? error.message : "Try again.")
      )
      .finally(() => setLoading(false));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [token]);

  // The built-in "All songs" playlist is virtual: it always mirrors every
  // audio file on the server, so it can never go stale and needs no storage.
  const allSongsPlaylist: Playlist = {
    id: 0,
    userId: user.id,
    name: "All songs",
    trackCount: files.length,
    createdAt: ""
  };

  function allSongsTracks(): PlaylistTrack[] {
    return files.map((file, index) => ({ ...file, position: index + 1 }));
  }

  function openAllSongs() {
    setOpenPlaylist({ playlist: allSongsPlaylist, tracks: allSongsTracks() });
  }

  async function refresh() {
    const [filesResponse, playlistsResponse] = await Promise.all([
      listFiles(token),
      listPlaylists(token)
    ]);
    setFiles((filesResponse.files ?? []).filter(isAudio));
    setPlaylists(playlistsResponse.playlists ?? []);
    // Keep the open "All songs" view in sync when songs change.
    if (openPlaylist?.playlist.id === 0) {
      setOpenPlaylist({ playlist: allSongsPlaylist, tracks: allSongsTracks() });
    }
  }

  async function loadPlaylistDetail(id: number | undefined | null) {
    if (id === undefined || id === null) {
      return null;
    }
    const detail = await getPlaylist(token, id);
    setOpenPlaylist(detail);
    return detail;
  }

  async function handleRefresh() {
    setRefreshing(true);
    try {
      await refresh();
      if (openPlaylist && openPlaylist.playlist.id !== 0) {
        await loadPlaylistDetail(openPlaylist.playlist.id);
      }
    } catch (error) {
      Alert.alert("Refresh failed", error instanceof Error ? error.message : "Try again.");
    } finally {
      setRefreshing(false);
    }
  }

  function streamUrl(file: BackedUpFile) {
    return `${fileContentUrl(file.id)}?token=${encodeURIComponent(token)}`;
  }

  // playTrack loads a queue and starts playing the track at index. Used by
  // every "play" entry point (files, playlists, queue jumps).
  function playTrack(list: BackedUpFile[], title: string, index: number) {
    if (list.length === 0 || index < 0 || index >= list.length) {
      return;
    }
    setQueue(list);
    setQueueTitle(title);
    setCurrentIndex(index);
    player.replace(streamUrl(list[index]));
    player.play();
  }

  function handleTrackEnd() {
    if (repeatMode === "one") {
      player.seekTo(0);
      player.play();
      return;
    }
    if (queue.length === 0 || currentIndex === null) {
      return;
    }
    if (shuffle && queue.length > 1) {
      let pick = currentIndex;
      while (pick === currentIndex) {
        pick = Math.floor(Math.random() * queue.length);
      }
      playTrack(queue, queueTitle, pick);
      return;
    }
    if (currentIndex + 1 < queue.length) {
      playTrack(queue, queueTitle, currentIndex + 1);
    } else if (repeatMode === "all") {
      playTrack(queue, queueTitle, 0);
    } else {
      // Reached the end of the queue: stop, keeping the track on screen.
      setCurrentIndex(null);
    }
  }

  // Advance on natural track completion, guarded against re-entry while the
  // status is still reporting didJustFinish.
  const finishedRef = useRef(false);
  useEffect(() => {
    if (status.didJustFinish) {
      if (!finishedRef.current) {
        finishedRef.current = true;
        handleTrackEnd();
      }
    } else {
      finishedRef.current = false;
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [status.didJustFinish]);

  function togglePlay() {
    if (currentIndex === null) {
      return;
    }
    if (status.playing) {
      player.pause();
    } else {
      player.play();
    }
  }

  function next() {
    if (currentIndex === null || queue.length === 0) {
      return;
    }
    if (shuffle && queue.length > 1) {
      let pick = currentIndex;
      while (pick === currentIndex) {
        pick = Math.floor(Math.random() * queue.length);
      }
      playTrack(queue, queueTitle, pick);
      return;
    }
    if (currentIndex + 1 < queue.length) {
      playTrack(queue, queueTitle, currentIndex + 1);
    } else if (repeatMode === "all") {
      playTrack(queue, queueTitle, 0);
    } else {
      setCurrentIndex(null);
    }
  }

  function previous() {
    if (currentIndex === null || queue.length === 0) {
      return;
    }
    // Restart the track when it has been playing for a few seconds.
    if (status.currentTime > 3) {
      player.seekTo(0);
      return;
    }
    if (currentIndex > 0) {
      playTrack(queue, queueTitle, currentIndex - 1);
    } else if (repeatMode === "all") {
      playTrack(queue, queueTitle, queue.length - 1);
    } else {
      player.seekTo(0);
    }
  }

  function cycleRepeat() {
    setRepeatMode((mode) => (mode === "off" ? "all" : mode === "all" ? "one" : "off"));
  }

  function changeVolume(next: number) {
    setVolume(clamp(next, 0, 1));
    player.volume = clamp(next, 0, 1);
  }

  const currentTrack =
    currentIndex !== null && queue[currentIndex] ? queue[currentIndex] : undefined;
  const currentTrackId = currentTrack?.id;

  function goToCard(index: number) {
    setCardIndex(index);
    cardsRef.current?.scrollTo({ x: width * index, y: 0, animated: true });
  }

  async function addMusic() {
    setUploading(true);
    try {
      const result = await DocumentPicker.getDocumentAsync({
        copyToCacheDirectory: true,
        multiple: true,
        type: ["audio/*"]
      });
      if (result.canceled || result.assets.length === 0) {
        return;
      }
      let failed = 0;
      for (const asset of result.assets) {
        try {
          const name = asset.name ?? `song-${Date.now()}`;
          await uploadFile(token, {
            uri: asset.uri,
            name,
            mimeType: asset.mimeType ?? audioMimeForName(name)
          });
        } catch {
          failed += 1;
        }
      }
      await refresh();
      if (failed > 0) {
        Alert.alert(
          "Some uploads failed",
          `${failed} of ${result.assets.length} selected files could not be uploaded.`
        );
      }
    } catch (error) {
      Alert.alert(
        "Could not open file picker",
        error instanceof Error ? error.message : "Try again."
      );
    } finally {
      setUploading(false);
    }
  }

  function confirmDeleteFile(file: BackedUpFile) {
    Alert.alert("Delete song", `Remove "${file.name}" from the server?`, [
      { text: "Cancel", style: "cancel" },
      { text: "Delete", style: "destructive", onPress: () => removeFile(file) }
    ]);
  }

  async function removeFile(file: BackedUpFile) {
    try {
      await deleteFile(token, file.id);
      // Drop the deleted file from the queue and any open playlist. If it was
      // the track being played, stop playback too.
      if (currentTrackId === file.id) {
        player.pause();
        setCurrentIndex(null);
      }
      setQueue((prev) => prev.filter((track) => track.id !== file.id));
      await refresh();
      if (openPlaylist) {
        await loadPlaylistDetail(openPlaylist.playlist.id);
      }
    } catch (error) {
      Alert.alert("Could not delete song", error instanceof Error ? error.message : "Try again.");
    }
  }

  function openCreatePlaylist() {
    setPlaylistName("");
    setPlaylistModal({ mode: "create" });
  }

  function openRenamePlaylist(playlist: Playlist) {
    setPlaylistName(playlist.name);
    setPlaylistModal({ mode: "rename", playlist });
  }

  async function savePlaylist() {
    const modal = playlistModal;
    if (!modal) {
      return;
    }
    const name = playlistName.trim();
    if (name === "") {
      Alert.alert("Name required", "Give the playlist a name.");
      return;
    }
    try {
      if (modal.mode === "create") {
        const created = await createPlaylist(token, name);
        await refresh();
        // Open the new playlist straight away so tracks can be added.
        await openPlaylistDetail(created.playlist);
      } else {
        await renamePlaylist(token, modal.playlist.id, name);
        await refresh();
        if (openPlaylist && openPlaylist.playlist.id === modal.playlist.id) {
          await loadPlaylistDetail(modal.playlist.id);
        }
      }
      setPlaylistModal(null);
    } catch (error) {
      Alert.alert(
        "Could not save playlist",
        error instanceof Error ? error.message : "Try again."
      );
    }
  }

  async function openPlaylistDetail(playlist: Playlist) {
    await loadPlaylistDetail(playlist.id);
  }

  function confirmDeletePlaylist(playlist: Playlist) {
    Alert.alert("Delete playlist", `Delete "${playlist.name}"? Its tracks stay on the server.`, [
      { text: "Cancel", style: "cancel" },
      { text: "Delete", style: "destructive", onPress: () => removePlaylist(playlist) }
    ]);
  }

  async function removePlaylist(playlist: Playlist) {
    try {
      await deletePlaylist(token, playlist.id);
      if (openPlaylist?.playlist.id === playlist.id) {
        setOpenPlaylist(null);
      }
      await refresh();
    } catch (error) {
      Alert.alert(
        "Could not delete playlist",
        error instanceof Error ? error.message : "Try again."
      );
    }
  }

  function playPlaylist(playlist: Playlist, tracks: BackedUpFile[]) {
    if (tracks.length === 0) {
      Alert.alert("Nothing to play", "There are no songs here yet — add some first.");
      return;
    }
    playTrack(tracks, playlist.name, 0);
  }

  async function addTrackToOpenPlaylist(file: BackedUpFile) {
    if (!openPlaylist) {
      return;
    }
    try {
      await addPlaylistFile(token, openPlaylist.playlist.id, file.id);
      await loadPlaylistDetail(openPlaylist.playlist.id);
      await refresh();
    } catch (error) {
      Alert.alert("Could not add song", error instanceof Error ? error.message : "Try again.");
    }
  }

  async function removeTrackFromOpenPlaylist(file: BackedUpFile) {
    if (!openPlaylist) {
      return;
    }
    try {
      await removePlaylistFile(token, openPlaylist.playlist.id, file.id);
      await loadPlaylistDetail(openPlaylist.playlist.id);
      await refresh();
    } catch (error) {
      Alert.alert("Could not remove song", error instanceof Error ? error.message : "Try again.");
    }
  }

  // moveTrack swaps a playlist track up/down in the UI immediately, then
  // persists the new order to the server (rolling back on failure).
  async function moveTrack(index: number, direction: -1 | 1) {
    if (!openPlaylist || openPlaylist.playlist.id === 0 || reordering) {
      return;
    }
    const target = index + direction;
    const tracks = openPlaylist.tracks;
    if (target < 0 || target >= tracks.length) {
      return;
    }
    const next = [...tracks];
    const [moved] = next.splice(index, 1);
    next.splice(target, 0, moved);

    setOpenPlaylist({ playlist: openPlaylist.playlist, tracks: next });
    setReordering(true);
    try {
      const detail = await reorderPlaylist(
        token,
        openPlaylist.playlist.id,
        next.map((track) => track.id)
      );
      setOpenPlaylist(detail);
      await refresh();
    } catch (error) {
      await loadPlaylistDetail(openPlaylist.playlist.id);
      Alert.alert("Could not reorder", error instanceof Error ? error.message : "Try again.");
    } finally {
      setReordering(false);
    }
  }

  async function addFileToPlaylist(playlist: Playlist) {
    if (!addToFile) {
      return;
    }
    try {
      await addPlaylistFile(token, playlist.id, addToFile.id);
      if (openPlaylist?.playlist.id === playlist.id) {
        await loadPlaylistDetail(playlist.id);
      }
      await refresh();
      setAddToFile(null);
    } catch (error) {
      Alert.alert("Could not add song", error instanceof Error ? error.message : "Try again.");
    }
  }

  async function toggleFavorite(file: BackedUpFile) {
    try {
      const result = await setFavorite(token, file.id, !file.favorite);
      setFiles((prev) => prev.map((f) => (f.id === file.id ? result.file : f)));
    } catch (error) {
      Alert.alert(
        "Could not update favorite",
        error instanceof Error ? error.message : "Try again."
      );
    }
  }

  function openRename(file: BackedUpFile) {
    setRenameTarget(file);
    setRenameName(file.name);
  }

  async function saveRename() {
    if (!renameTarget) {
      return;
    }
    const name = renameName.trim();
    if (!name) {
      return;
    }
    setRenaming(true);
    try {
      await renameFile(token, renameTarget.id, name);
      setRenameTarget(null);
      await refresh();
      if (openPlaylist) {
        await loadPlaylistDetail(openPlaylist.playlist.id);
      }
    } catch (error) {
      Alert.alert("Could not rename", error instanceof Error ? error.message : "Try again.");
    } finally {
      setRenaming(false);
    }
  }

  // shareFile hands a song to the OS share sheet; downloadFile saves it to
  // the device's documents folder. Both stream the verified server bytes.
  async function shareFile(file: BackedUpFile) {
    if (Platform.OS === "web") {
      await Linking.openURL(`${fileContentUrl(file.id)}?token=${encodeURIComponent(token)}`);
      return;
    }
    try {
      const uri = await File.downloadFileAsync(
        `${fileContentUrl(file.id)}?token=${encodeURIComponent(token)}`,
        new File(Paths.cache, sanitizeFileName(file.name)),
        { idempotent: true }
      );
      if (!(await Sharing.isAvailableAsync())) {
        Alert.alert("No app available", "No app on this device can share this file.");
        return;
      }
      await Sharing.shareAsync(uri.uri, {
        mimeType: file.contentType,
        dialogTitle: `Share ${file.name}`
      });
    } catch (error) {
      Alert.alert("Could not share", error instanceof Error ? error.message : "Try again.");
    }
  }

  async function downloadFile(file: BackedUpFile) {
    if (Platform.OS === "web") {
      await Linking.openURL(`${fileContentUrl(file.id)}?token=${encodeURIComponent(token)}`);
      return;
    }
    try {
      const download = await File.downloadFileAsync(
        `${fileContentUrl(file.id)}?token=${encodeURIComponent(token)}`,
        new File(Paths.document, sanitizeFileName(file.name)),
        { idempotent: true }
      );
      Alert.alert("Downloaded", `Saved to ${download.uri}`);
    } catch (error) {
      Alert.alert("Could not download", error instanceof Error ? error.message : "Try again.");
    }
  }

  const candidatesForOpenPlaylist = openPlaylist
    ? files.filter((file) => !openPlaylist.tracks.some((track) => track.id === file.id))
    : [];

  if (loading) {
    return (
      <View style={styles.center}>
        <ActivityIndicator color={theme.colors.primary} size="large" />
      </View>
    );
  }

  return (
    <View style={styles.root}>
      <View style={styles.header}>
        <View>
          <Text style={styles.title}>Music</Text>
          <Text style={styles.subtitle}>Signed in as {user.username}</Text>
        </View>
        <View style={styles.tabs}>
          {["Player", "Playlists", "Files"].map((label, index) => (
            <Pressable
              key={label}
              onPress={() => goToCard(index)}
              style={[styles.tab, cardIndex === index && styles.tabActive]}
            >
              <Text style={[styles.tabText, cardIndex === index && styles.tabTextActive]}>
                {label}
              </Text>
            </Pressable>
          ))}
        </View>
      </View>

      <ScrollView
        ref={cardsRef}
        decelerationRate="fast"
        horizontal
        onMomentumScrollEnd={(event) => {
          const page = Math.round(event.nativeEvent.contentOffset.x / width);
          setCardIndex(clamp(page, 0, 2));
        }}
        pagingEnabled
        showsHorizontalScrollIndicator={false}
        style={styles.cards}
      >
        <View style={{ width }}>
          <PlayerCard
            currentIndex={currentIndex}
            currentTime={status.currentTime}
            duration={status.duration}
            isBuffering={status.isBuffering}
            isLoaded={status.isLoaded}
            onNext={next}
            onPlayQueueTrack={(index) => playTrack(queue, queueTitle, index)}
            onPrevious={previous}
            onRepeat={cycleRepeat}
            onSeek={(seconds) => player.seekTo(seconds)}
            onShuffle={() => setShuffle((value) => !value)}
            onTogglePlay={togglePlay}
            onVolume={changeVolume}
            playing={status.playing}
            queue={queue}
            queueTitle={queueTitle}
            refreshControl={
              <RefreshControl onRefresh={handleRefresh} refreshing={refreshing} tintColor={theme.colors.primary} />
            }
            repeatMode={repeatMode}
            shuffle={shuffle}
            token={token}
            volume={volume}
          />
        </View>
        <View style={{ width }}>
          <PlaylistsCard
            currentTrackId={currentTrackId}
            files={files}
            onAddTrack={addTrackToOpenPlaylist}
            onAddTracksPress={() => setAddTracksOpen(true)}
            onBack={() => setOpenPlaylist(null)}
            onCreatePress={openCreatePlaylist}
            onDelete={confirmDeletePlaylist}
            onOpen={openPlaylistDetail}
            onOpenAllSongs={openAllSongs}
            onPlayAll={playPlaylist}
            onMoveTrack={moveTrack}
            onPlayTrack={(tracks, index) => playTrack(tracks, openPlaylist?.playlist.name ?? "", index)}
            onRemoveTrack={removeTrackFromOpenPlaylist}
            onRenamePress={openRenamePlaylist}
            open={openPlaylist}
            playlists={playlists}
            reordering={reordering}
            refreshControl={
              <RefreshControl onRefresh={handleRefresh} refreshing={refreshing} tintColor={theme.colors.primary} />
            }
          />
        </View>
        <View style={{ width }}>
          <FilesCard
            currentTrackId={currentTrackId}
            files={files}
            onAddToPlaylistPress={setAddToFile}
            onDelete={confirmDeleteFile}
            onDownload={downloadFile}
            onPlayFile={(index) => playTrack(files, "All music", index)}
            onRename={openRename}
            onShare={shareFile}
            onToggleFavorite={toggleFavorite}
            onUpload={addMusic}
            refreshControl={
              <RefreshControl onRefresh={handleRefresh} refreshing={refreshing} tintColor={theme.colors.primary} />
            }
            uploading={uploading}
          />
        </View>
      </ScrollView>

      {/* Create / rename playlist modal. */}
      <Modal
        animationType="slide"
        onRequestClose={() => setPlaylistModal(null)}
        transparent
        visible={playlistModal !== null}
      >
        <KeyboardAvoidingView
          behavior={Platform.OS === "ios" ? "padding" : undefined}
          style={styles.modalOverlay}
        >
          <View style={styles.modalCard}>
            <Text style={styles.modalTitle}>
              {playlistModal?.mode === "rename" ? "Rename playlist" : "New playlist"}
            </Text>
            <TextInput
              autoFocus
              onChangeText={setPlaylistName}
              onSubmitEditing={savePlaylist}
              placeholder="Playlist name"
              placeholderTextColor={theme.colors.textFaint}
              returnKeyType="done"
              style={styles.input}
              value={playlistName}
            />
            <Pressable
              onPress={savePlaylist}
              style={({ pressed }) => [styles.primaryButton, pressed && styles.pressed]}
            >
              <Text style={styles.primaryText}>Save</Text>
            </Pressable>
            <Pressable
              onPress={() => setPlaylistModal(null)}
              style={({ pressed }) => [styles.secondaryButton, pressed && styles.pressed]}
            >
              <Text style={styles.secondaryText}>Cancel</Text>
            </Pressable>
          </View>
        </KeyboardAvoidingView>
      </Modal>

      {/* Add music to the open playlist. */}
      <Modal
        animationType="slide"
        onRequestClose={() => setAddTracksOpen(false)}
        transparent
        visible={addTracksOpen}
      >
        <KeyboardAvoidingView
          behavior={Platform.OS === "ios" ? "padding" : undefined}
          style={styles.modalOverlay}
        >
          <View style={[styles.modalCard, styles.pickerCard]}>
            <Text style={styles.modalTitle}>
              Add music to “{openPlaylist?.playlist.name ?? ""}”
            </Text>
            <ScrollView keyboardShouldPersistTaps="handled" style={styles.pickerList}>
              {candidatesForOpenPlaylist.length === 0 ? (
                <Text style={styles.panelBody}>
                  No more music to add — upload songs from the Files card first.
                </Text>
              ) : (
                candidatesForOpenPlaylist.map((file) => (
                  <View key={file.id} style={styles.pickerRow}>
                    <View style={styles.userInfo}>
                      <Text numberOfLines={1} style={styles.pickerName}>
                        {displayTitle(file)}
                      </Text>
                      <Text style={styles.pickerMeta}>
                        {displaySubtitle(file) ? `${displaySubtitle(file)} · ` : ""}
                        {formatBytes(file.size)}
                      </Text>
                    </View>
                    <Pressable
                      onPress={() => addTrackToOpenPlaylist(file)}
                      style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
                    >
                      <Ionicons name="add-circle" color={theme.colors.primary} size={26} />
                    </Pressable>
                  </View>
                ))
              )}
            </ScrollView>
            <Pressable
              onPress={() => setAddTracksOpen(false)}
              style={({ pressed }) => [styles.secondaryButton, pressed && styles.pressed]}
            >
              <Text style={styles.secondaryText}>Close</Text>
            </Pressable>
          </View>
        </KeyboardAvoidingView>
      </Modal>

      {/* Add a single file to a playlist (from the Files card). */}
      <Modal
        animationType="slide"
        onRequestClose={() => setAddToFile(null)}
        transparent
        visible={addToFile !== null}
      >
        <KeyboardAvoidingView
          behavior={Platform.OS === "ios" ? "padding" : undefined}
          style={styles.modalOverlay}
        >
          <View style={[styles.modalCard, styles.pickerCard]}>
            <Text numberOfLines={1} style={styles.modalTitle}>
              Add “{addToFile ? displayTitle(addToFile) : ""}” to…
            </Text>
            <ScrollView keyboardShouldPersistTaps="handled" style={styles.pickerList}>
              {playlists.length === 0 ? (
                <Text style={styles.panelBody}>
                  No playlists yet — create one to organize your songs.
                </Text>
              ) : (
                playlists.map((playlist) => (
                  <View key={playlist.id} style={styles.pickerRow}>
                    <View style={styles.userInfo}>
                      <Text numberOfLines={1} style={styles.pickerName}>
                        {playlist.name}
                      </Text>
                      <Text style={styles.pickerMeta}>
                        {playlist.trackCount} {playlist.trackCount === 1 ? "track" : "tracks"}
                      </Text>
                    </View>
                    <Pressable
                      onPress={() => addFileToPlaylist(playlist)}
                      style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
                    >
                      <Ionicons name="add-circle" color={theme.colors.primary} size={26} />
                    </Pressable>
                  </View>
                ))
              )}
            </ScrollView>
            <Pressable
              onPress={openCreatePlaylist}
              style={({ pressed }) => [styles.primaryButton, pressed && styles.pressed]}
            >
              <Text style={styles.primaryText}>New playlist</Text>
            </Pressable>
            <Pressable
              onPress={() => setAddToFile(null)}
              style={({ pressed }) => [styles.secondaryButton, pressed && styles.pressed]}
            >
              <Text style={styles.secondaryText}>Close</Text>
            </Pressable>
          </View>
        </KeyboardAvoidingView>
      </Modal>

      {/* Rename a music file. */}
      <Modal
        animationType="slide"
        onRequestClose={() => setRenameTarget(null)}
        transparent
        visible={renameTarget !== null}
      >
        <KeyboardAvoidingView
          behavior={Platform.OS === "ios" ? "padding" : undefined}
          style={styles.modalOverlay}
        >
          <View style={styles.modalCard}>
            <Text style={styles.modalTitle}>Rename song</Text>
            <TextInput
              autoFocus
              onChangeText={setRenameName}
              onSubmitEditing={saveRename}
              placeholder="New file name"
              placeholderTextColor={theme.colors.textFaint}
              returnKeyType="done"
              style={styles.input}
              value={renameName}
            />
            <Pressable
              disabled={renaming || !renameName.trim()}
              onPress={saveRename}
              style={({ pressed }) => [
                styles.primaryButton,
                (renaming || !renameName.trim()) && styles.disabled,
                pressed && styles.pressed
              ]}
            >
              <Text style={styles.primaryText}>{renaming ? "Saving..." : "Save"}</Text>
            </Pressable>
            <Pressable
              onPress={() => setRenameTarget(null)}
              style={({ pressed }) => [styles.secondaryButton, pressed && styles.pressed]}
            >
              <Text style={styles.secondaryText}>Cancel</Text>
            </Pressable>
          </View>
        </KeyboardAvoidingView>
      </Modal>
    </View>
  );
}

type RefreshControlElement = React.ReactElement<React.ComponentProps<typeof RefreshControl>>;

function PlayerCard({
  currentIndex,
  currentTime,
  duration,
  isBuffering,
  isLoaded,
  onNext,
  onPlayQueueTrack,
  onPrevious,
  onRepeat,
  onSeek,
  onShuffle,
  onTogglePlay,
  onVolume,
  playing,
  queue,
  queueTitle,
  refreshControl,
  repeatMode,
  shuffle,
  token,
  volume
}: {
  currentIndex: number | null;
  currentTime: number;
  duration: number;
  isBuffering: boolean;
  isLoaded: boolean;
  onNext: () => void;
  onPlayQueueTrack: (index: number) => void;
  onPrevious: () => void;
  onRepeat: () => void;
  onSeek: (seconds: number) => void;
  onShuffle: () => void;
  onTogglePlay: () => void;
  onVolume: (volume: number) => void;
  playing: boolean;
  queue: BackedUpFile[];
  queueTitle: string;
  refreshControl: RefreshControlElement;
  repeatMode: RepeatMode;
  shuffle: boolean;
  token: string;
  volume: number;
}) {
  const { styles, theme } = useThemeStyles(createStyles);
  const track = currentIndex !== null && queue[currentIndex] ? queue[currentIndex] : undefined;
  const position = isFinite(currentTime) && currentTime > 0 ? currentTime : 0;
  const total = isFinite(duration) && duration > 0 ? duration : 0;

  return (
    <ScrollView
      contentContainerStyle={styles.cardContent}
      refreshControl={refreshControl}
      style={styles.cardScroll}
    >
      <TrackArtwork file={track} token={token} />

      <Text numberOfLines={1} style={styles.nowTitle}>
        {track ? displayTitle(track) : "Nothing playing"}
      </Text>
      <Text numberOfLines={1} style={styles.nowSubtitle}>
        {track ? displaySubtitle(track) || queueTitle || "BitBites music" : "Pick a song from Files or a playlist"}
      </Text>

      {track && isLoaded ? (
        <>
          <View style={styles.seekWrap}>
            <Slider max={total} onSeek={onSeek} value={Math.min(position, total)} />
          </View>
          <View style={styles.timeRow}>
            <Text style={styles.timeText}>{formatTime(position)}</Text>
            <Text style={styles.timeText}>{formatTime(total)}</Text>
          </View>
        </>
      ) : (
        <View style={styles.seekWrap} />
      )}

      <View style={styles.controlsRow}>
        <Pressable
          onPress={onRepeat}
          style={({ pressed }) => [styles.controlButton, pressed && styles.pressed]}
        >
          <View>
            <Ionicons
              color={repeatMode === "off" ? theme.colors.textFaint : theme.colors.primary}
              name={repeatMode === "off" ? "repeat-outline" : "repeat"}
              size={22}
            />
            {repeatMode === "one" ? (
              <Text style={styles.repeatOne}>1</Text>
            ) : null}
          </View>
        </Pressable>

        <Pressable
          onPress={onPrevious}
          style={({ pressed }) => [styles.controlButton, pressed && styles.pressed]}
        >
          <Ionicons color={theme.colors.primary} name="play-skip-back" size={30} />
        </Pressable>

        <Pressable
          disabled={!track}
          onPress={onTogglePlay}
          style={({ pressed }) => [
            styles.playButton,
            !track && styles.disabled,
            pressed && styles.pressed
          ]}
        >
          {isBuffering && playing ? (
            <ActivityIndicator color={theme.colors.onAccent} size="small" />
          ) : (
            <Ionicons color={theme.colors.onAccent} name={playing ? "pause" : "play"} size={34} />
          )}
        </Pressable>

        <Pressable
          onPress={onNext}
          style={({ pressed }) => [styles.controlButton, pressed && styles.pressed]}
        >
          <Ionicons color={theme.colors.primary} name="play-skip-forward" size={30} />
        </Pressable>

        <Pressable
          onPress={onShuffle}
          style={({ pressed }) => [styles.controlButton, pressed && styles.pressed]}
        >
          <Ionicons
            color={shuffle ? theme.colors.primary : theme.colors.textFaint}
            name={shuffle ? "shuffle" : "shuffle-outline"}
            size={22}
          />
        </Pressable>
      </View>

      <View style={styles.volumeRow}>
        <Ionicons color={theme.colors.textFaint} name="volume-low" size={18} />
        <View style={styles.volumeSlider}>
          <Slider max={1} onSeek={onVolume} onSliding={onVolume} value={volume} />
        </View>
        <Ionicons color={theme.colors.textFaint} name="volume-high" size={18} />
      </View>

      <View style={styles.upNext}>
        <Text style={styles.panelTitle}>Up next</Text>
        {queue.length === 0 ? (
          <Text style={styles.panelBody}>Nothing queued yet.</Text>
        ) : (
          queue.map((item, index) => (
            <Pressable
              key={item.id}
              onPress={() => onPlayQueueTrack(index)}
              style={({ pressed }) => [
                styles.trackRow,
                index === currentIndex && styles.trackRowActive,
                pressed && styles.pressed
              ]}
            >
              <Ionicons
                color={index === currentIndex ? theme.colors.primary : theme.colors.textFaint}
                name={index === currentIndex ? "volume-high" : "musical-note"}
                size={16}
              />
              <Text
                numberOfLines={1}
                style={[styles.trackName, index === currentIndex && styles.trackNameActive]}
              >
                {displayTitle(item)}
              </Text>
              <Text style={styles.trackMeta}>
                {item.durationSeconds ? formatDuration(item.durationSeconds) : formatBytes(item.size)}
              </Text>
            </Pressable>
          ))
        )}
      </View>
    </ScrollView>
  );
}

function PlaylistsCard({
  currentTrackId,
  files,
  onAddTrack,
  onAddTracksPress,
  onBack,
  onCreatePress,
  onDelete,
  onMoveTrack,
  onOpen,
  onOpenAllSongs,
  onPlayAll,
  onPlayTrack,
  onRemoveTrack,
  onRenamePress,
  open,
  playlists,
  refreshControl,
  reordering
}: {
  currentTrackId?: number;
  files: BackedUpFile[];
  onAddTrack: (file: BackedUpFile) => void;
  onAddTracksPress: () => void;
  onBack: () => void;
  onCreatePress: () => void;
  onDelete: (playlist: Playlist) => void;
  onMoveTrack: (index: number, direction: -1 | 1) => void;
  onOpen: (playlist: Playlist) => void;
  onOpenAllSongs: () => void;
  onPlayAll: (playlist: Playlist, tracks: BackedUpFile[]) => void;
  onPlayTrack: (tracks: BackedUpFile[], index: number) => void;
  onRemoveTrack: (file: BackedUpFile) => void;
  onRenamePress: (playlist: Playlist) => void;
  open: PlaylistDetail | null;
  playlists: Playlist[];
  refreshControl: RefreshControlElement;
  reordering: boolean;
}) {
  const { styles, theme } = useThemeStyles(createStyles);

  function showPlaylistMenu(playlist: Playlist) {
    Alert.alert(playlist.name, undefined, [
      { text: "Open", onPress: () => onOpen(playlist) },
      { text: "Rename", onPress: () => onRenamePress(playlist) },
      { text: "Delete", style: "destructive", onPress: () => onDelete(playlist) },
      { text: "Cancel", style: "cancel" }
    ]);
  }

  if (open) {
    // The built-in "All songs" view mirrors every audio file automatically,
    // so it has no add/remove actions — those only apply to saved playlists.
    const isAllSongs = open.playlist.id === 0;
    return (
      <ScrollView
        contentContainerStyle={styles.cardContent}
        refreshControl={refreshControl}
        style={styles.cardScroll}
      >
        <View style={styles.detailHeader}>
          <Pressable
            onPress={onBack}
            style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
          >
            <Ionicons color={theme.colors.primary} name="arrow-back" size={24} />
          </Pressable>
          <View style={styles.detailHeaderText}>
            <Text numberOfLines={1} style={styles.adminTitle}>
              {open.playlist.name}
            </Text>
            <Text style={styles.subtitle}>
              {open.playlist.trackCount} {open.playlist.trackCount === 1 ? "track" : "tracks"}
            </Text>
          </View>
        </View>

        <View style={styles.rowButtons}>
          <Pressable
            onPress={() => onPlayAll(open.playlist, open.tracks)}
            style={({ pressed }) => [styles.primaryButton, styles.smallButton, pressed && styles.pressed]}
          >
            <Text style={styles.primaryText}>Play all</Text>
          </Pressable>
          {!isAllSongs ? (
            <Pressable
              onPress={onAddTracksPress}
              style={({ pressed }) => [styles.secondaryButton, styles.smallButton, pressed && styles.pressed]}
            >
              <Text style={styles.secondaryText}>Add music</Text>
            </Pressable>
          ) : null}
        </View>

        {open.tracks.length === 0 ? (
          <View style={styles.statusPanel}>
            <Text style={styles.panelTitle}>
              {isAllSongs ? "No music yet" : "Empty playlist"}
            </Text>
            <Text style={styles.panelBody}>
              {isAllSongs
                ? "Upload songs from the Files card and they will appear here automatically."
                : "Tap “Add music” to pull songs in from your backed-up files."}
            </Text>
          </View>
        ) : (
          open.tracks.map((track, index) => (
            <View
              key={track.id}
              style={[styles.trackRow, track.id === currentTrackId && styles.trackRowActive]}
            >
              <Text style={styles.position}>{track.position}</Text>
              <View style={styles.userInfo}>
                <Text numberOfLines={1} style={styles.trackName}>
                  {displayTitle(track)}
                </Text>
                <Text style={styles.trackMeta}>
                  {trackMetaLine(track) ? `${trackMetaLine(track)} · ` : ""}
                  {formatBytes(track.size)}
                </Text>
              </View>
              <Pressable
                onPress={() => onPlayTrack(open.tracks, index)}
                style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
              >
                <Ionicons
                  color={theme.colors.primary}
                  name={track.id === currentTrackId ? "volume-high" : "play-circle"}
                  size={26}
                />
              </Pressable>
              {!isAllSongs ? (
                <>
                  <View style={styles.reorderButtons}>
                    <Pressable
                      disabled={reordering || index === 0}
                      onPress={() => onMoveTrack(index, -1)}
                      style={({ pressed }) => [
                        styles.iconButton,
                        (reordering || index === 0) && styles.disabled,
                        pressed && styles.pressed
                      ]}
                    >
                      <Ionicons color={theme.colors.textFaint} name="chevron-up" size={18} />
                    </Pressable>
                    <Pressable
                      disabled={reordering || index === open.tracks.length - 1}
                      onPress={() => onMoveTrack(index, 1)}
                      style={({ pressed }) => [
                        styles.iconButton,
                        (reordering || index === open.tracks.length - 1) && styles.disabled,
                        pressed && styles.pressed
                      ]}
                    >
                      <Ionicons color={theme.colors.textFaint} name="chevron-down" size={18} />
                    </Pressable>
                  </View>
                  <Pressable
                    onPress={() => onRemoveTrack(track)}
                    style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
                  >
                    <Ionicons color={theme.colors.danger} name="remove-circle-outline" size={24} />
                  </Pressable>
                </>
              ) : null}
            </View>
          ))
        )}
        <Text style={styles.cardMeta}>
          {files.length} {files.length === 1 ? "song" : "songs"} on this device
        </Text>
      </ScrollView>
    );
  }

  return (
    <ScrollView
      contentContainerStyle={styles.cardContent}
      refreshControl={refreshControl}
      style={styles.cardScroll}
    >
      <View style={styles.rowButtons}>
        <Text style={styles.panelTitle}>Playlists ({playlists.length})</Text>
        <Pressable
          onPress={onCreatePress}
          style={({ pressed }) => [styles.primaryButton, styles.smallButton, pressed && styles.pressed]}
        >
          <Text style={styles.primaryText}>＋ New</Text>
        </Pressable>
      </View>

      {/* Built-in playlist: always contains every song on the device. */}
      <Pressable
        onPress={onOpenAllSongs}
        style={({ pressed }) => [styles.trackRow, pressed && styles.pressed]}
      >
        <Ionicons color={theme.colors.primary} name="musical-notes" size={20} />
        <View style={styles.userInfo}>
          <Text numberOfLines={1} style={styles.trackName}>
            All songs
          </Text>
          <Text style={styles.trackMeta}>
            {files.length} {files.length === 1 ? "song" : "songs"} · automatic
          </Text>
        </View>
        <Ionicons color={theme.colors.textFaint} name="chevron-forward" size={18} />
      </Pressable>

      {playlists.length === 0 ? (
        <View style={styles.playlistsEmpty}>
          <Ionicons name="musical-notes" color={theme.colors.textFaint} size={40} />
          <Text style={styles.playlistsEmptyTitle}>No playlists yet</Text>
          <Text style={styles.playlistsEmptyBody}>
            Create your first playlist to organize your music.
          </Text>
          <Pressable
            onPress={onCreatePress}
            style={({ pressed }) => [
              styles.primaryButton,
              styles.smallButton,
              pressed && styles.pressed
            ]}
          >
            <Text style={styles.primaryText}>Create playlist</Text>
          </Pressable>
        </View>
      ) : (
        <>
          <Text style={styles.playlistsSectionLabel}>YOUR PLAYLISTS</Text>
          {playlists.map((playlist) => (
            <View key={playlist.id} style={styles.trackRow}>
              <View style={styles.playlistIcon}>
                <Ionicons name="headset" color={theme.colors.primary} size={18} />
              </View>
              <Pressable
                onPress={() => onOpen(playlist)}
                style={({ pressed }) => [styles.userInfo, pressed && styles.pressed]}
              >
                <Text numberOfLines={1} style={styles.trackName}>
                  {playlist.name}
                </Text>
                <Text style={styles.trackMeta}>
                  {playlist.trackCount} {playlist.trackCount === 1 ? "track" : "tracks"}
                </Text>
              </Pressable>
              <Pressable
                onPress={() => showPlaylistMenu(playlist)}
                style={({ pressed }) => [styles.moreButton, pressed && styles.pressed]}
              >
                <Ionicons name="ellipsis-horizontal" color={theme.colors.textMuted} size={18} />
              </Pressable>
              <Ionicons color={theme.colors.textFaint} name="chevron-forward" size={16} />
            </View>
          ))}
        </>
      )}
      <Text style={styles.cardMeta}>Tap a playlist to open it and play its tracks.</Text>
    </ScrollView>
  );
}

function FilesCard({
  currentTrackId,
  files,
  onAddToPlaylistPress,
  onDelete,
  onDownload,
  onPlayFile,
  onRename,
  onShare,
  onToggleFavorite,
  onUpload,
  refreshControl,
  uploading
}: {
  currentTrackId?: number;
  files: BackedUpFile[];
  onAddToPlaylistPress: (file: BackedUpFile) => void;
  onDelete: (file: BackedUpFile) => void;
  onDownload: (file: BackedUpFile) => void;
  onPlayFile: (index: number) => void;
  onRename: (file: BackedUpFile) => void;
  onShare: (file: BackedUpFile) => void;
  onToggleFavorite: (file: BackedUpFile) => void;
  onUpload: () => void;
  refreshControl: RefreshControlElement;
  uploading: boolean;
}) {
  const { styles, theme } = useThemeStyles(createStyles);
  const [searchQuery, setSearchQuery] = useState("");
  const [songFilter, setSongFilter] = useState<SongFilter>("all");
  const query = searchQuery.trim().toLowerCase();
  const visibleFiles = files.filter(
    (file) =>
      (query === "" ||
        `${file.name} ${file.title ?? ""} ${file.artist ?? ""} ${file.album ?? ""}`
          .toLowerCase()
          .includes(query)) &&
      (songFilter !== "favorites" || file.favorite) &&
      (songFilter !== "recent" || isRecentlyAdded(file))
  );

  return (
    <ScrollView
      contentContainerStyle={styles.cardContent}
      refreshControl={refreshControl}
      style={styles.cardScroll}
    >
      <View style={styles.rowButtons}>
        <Text style={styles.panelTitle}>Music files ({files.length})</Text>
        <Pressable
          disabled={uploading}
          onPress={onUpload}
          style={({ pressed }) => [
            styles.primaryButton,
            styles.smallButton,
            uploading && styles.disabled,
            pressed && styles.pressed
          ]}
        >
          <Text style={styles.primaryText}>{uploading ? "Importing…" : "Import"}</Text>
        </Pressable>
      </View>

      <View style={styles.searchRow}>
        <View style={styles.searchBox}>
          <Ionicons name="search" color={theme.colors.textFaint} size={16} />
          <TextInput
            autoCapitalize="none"
            autoCorrect={false}
            onChangeText={setSearchQuery}
            placeholder="Search songs, artists, albums…"
            placeholderTextColor={theme.colors.textFaint}
            style={styles.searchInput}
            value={searchQuery}
          />
          {searchQuery !== "" ? (
            <Pressable onPress={() => setSearchQuery("")} style={styles.searchClear}>
              <Ionicons name="close-circle" color={theme.colors.textFaint} size={16} />
            </Pressable>
          ) : null}
        </View>
        <ScrollView
          contentContainerStyle={styles.filterChips}
          horizontal
          showsHorizontalScrollIndicator={false}
          style={styles.filterScroll}
        >
          {[
            { key: "all" as const, label: "All" },
            { key: "favorites" as const, label: "Favorites" },
            { key: "recent" as const, label: "Recently added" }
          ].map((item) => (
            <Pressable
              key={item.key}
              onPress={() => setSongFilter(item.key)}
              style={[styles.filterChip, songFilter === item.key && styles.filterChipActive]}
            >
              {item.key === "favorites" ? (
                <Ionicons
                  color={songFilter === item.key ? theme.colors.primary : theme.colors.textMuted}
                  name="star"
                  size={12}
                />
              ) : null}
              <Text
                style={[
                  styles.filterChipText,
                  songFilter === item.key && styles.filterChipTextActive
                ]}
              >
                {item.label}
              </Text>
            </Pressable>
          ))}
        </ScrollView>
      </View>

      {visibleFiles.length === 0 ? (
        <View style={styles.statusPanel}>
          <Text style={styles.panelTitle}>
            {files.length === 0 ? "No music yet" : "No matches"}
          </Text>
          <Text style={styles.panelBody}>
            {files.length === 0
              ? "Tap “Import” to back up songs from this device. They will stream from the server so they stay safe even if the phone is lost."
              : "No songs match this search or filter."}
          </Text>
        </View>
      ) : (
        visibleFiles.map((file, index) => (
          <View key={file.id} style={styles.trackRow}>
            <Pressable
              onPress={() => onPlayFile(index)}
              style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
            >
              <Ionicons
                color={theme.colors.primary}
                name={file.id === currentTrackId ? "volume-high" : "play-circle"}
                size={26}
              />
            </Pressable>
            <Pressable
              onPress={() => onPlayFile(index)}
              style={({ pressed }) => [styles.userInfo, pressed && styles.pressed]}
            >
              <Text numberOfLines={1} style={styles.trackName}>
                {displayTitle(file)}
              </Text>
              <Text numberOfLines={1} style={styles.trackMeta}>
                {trackMetaLine(file) ? `${trackMetaLine(file)} · ` : ""}
                {file.durationSeconds
                  ? formatDuration(file.durationSeconds)
                  : formatBytes(file.size)}
              </Text>
              <View style={styles.trackStatusRow}>
                <Ionicons name="checkmark-circle" color={theme.colors.success} size={11} />
                <Text style={styles.trackStatusText}>
                  Backed up · {formatDate(file.createdAt) || "Recently"}
                </Text>
              </View>
            </Pressable>
            <Pressable
              accessibilityLabel={file.favorite ? "Remove favorite" : "Favorite"}
              onPress={() => onToggleFavorite(file)}
              style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
            >
              <Ionicons
                color={file.favorite ? theme.colors.warning : theme.colors.textFaint}
                name={file.favorite ? "star" : "star-outline"}
                size={18}
              />
            </Pressable>
            <Pressable
              accessibilityLabel="Add to playlist"
              onPress={() => onAddToPlaylistPress(file)}
              style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
            >
              <Ionicons color={theme.colors.textFaint} name="list" size={20} />
            </Pressable>
            <Pressable
              accessibilityLabel="Download"
              onPress={() => onDownload(file)}
              style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
            >
              <Ionicons color={theme.colors.textFaint} name="download-outline" size={18} />
            </Pressable>
            <Pressable
              accessibilityLabel="Share"
              onPress={() => onShare(file)}
              style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
            >
              <Ionicons color={theme.colors.textFaint} name="share-outline" size={18} />
            </Pressable>
            <Pressable
              accessibilityLabel="Rename"
              onPress={() => onRename(file)}
              style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
            >
              <Ionicons color={theme.colors.textFaint} name="pencil" size={18} />
            </Pressable>
            <Pressable
              accessibilityLabel="Delete"
              onPress={() => onDelete(file)}
              style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
            >
              <Ionicons color={theme.colors.danger} name="trash-outline" size={18} />
            </Pressable>
          </View>
        ))
      )}
      <Text style={styles.cardMeta}>
        Songs stream from the backup server with SHA-256-verified bytes.
      </Text>
    </ScrollView>
  );
}

const createStyles = (theme: Theme) => {
  return StyleSheet.create({
  root: {
    flex: 1,
    backgroundColor: theme.colors.background
  },
  center: {
    flex: 1,
    alignItems: "center",
    justifyContent: "center"
  },
  header: {
    paddingHorizontal: 16,
    paddingTop: 12,
    paddingBottom: 8
  },
  title: {
    fontSize: 26,
    fontWeight: "700",
    color: theme.colors.text
  },
  subtitle: {
    fontSize: 13,
    color: theme.colors.textMuted,
    marginTop: 2
  },
  tabs: {
    flexDirection: "row",
    backgroundColor: theme.colors.track,
    borderRadius: 10,
    padding: 3,
    marginTop: 12
  },
  tab: {
    flex: 1,
    paddingVertical: 8,
    borderRadius: 8,
    alignItems: "center"
  },
  tabActive: {
    backgroundColor: theme.colors.card
  },
  tabText: {
    fontSize: 14,
    fontWeight: "600",
    color: theme.colors.textMuted
  },
  tabTextActive: {
    color: theme.colors.primary
  },
  cards: {
    flex: 1
  },
  cardScroll: {
    flex: 1
  },
  cardContent: {
    padding: 16,
    paddingBottom: 104
  },
  artwork: {
    width: 160,
    height: 160,
    borderRadius: 20,
    backgroundColor: theme.colors.primary,
    alignItems: "center",
    justifyContent: "center",
    alignSelf: "center",
    marginTop: 8,
    marginBottom: 20
  },
  nowTitle: {
    fontSize: 22,
    fontWeight: "700",
    color: theme.colors.text,
    textAlign: "center"
  },
  nowSubtitle: {
    fontSize: 14,
    color: theme.colors.textMuted,
    textAlign: "center",
    marginTop: 4,
    marginBottom: 8
  },
  seekWrap: {
    marginTop: 16,
    marginBottom: 4
  },
  timeRow: {
    flexDirection: "row",
    justifyContent: "space-between",
    marginTop: 4
  },
  timeText: {
    fontSize: 12,
    color: theme.colors.textMuted
  },
  controlsRow: {
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "center",
    marginTop: 20
  },
  controlButton: {
    padding: 10,
    marginHorizontal: 6
  },
  playButton: {
    width: 68,
    height: 68,
    borderRadius: 34,
    backgroundColor: theme.colors.primary,
    alignItems: "center",
    justifyContent: "center",
    marginHorizontal: 10
  },
  repeatOne: {
    position: "absolute",
    right: -6,
    top: -4,
    fontSize: 9,
    fontWeight: "800",
    color: theme.colors.primary
  },
  volumeRow: {
    flexDirection: "row",
    alignItems: "center",
    marginTop: 26,
    paddingHorizontal: 12
  },
  volumeSlider: {
    flex: 1,
    marginHorizontal: 10
  },
  sliderTouch: {
    height: 28,
    justifyContent: "center"
  },
  sliderTrack: {
    height: 5,
    borderRadius: 3,
    backgroundColor: theme.colors.track
  },
  sliderFill: {
    height: 5,
    borderRadius: 3,
    backgroundColor: theme.colors.primary
  },
  sliderKnob: {
    position: "absolute",
    width: 16,
    height: 16,
    borderRadius: 8,
    backgroundColor: theme.colors.card,
    borderWidth: 2,
    borderColor: theme.colors.primary,
    marginLeft: -8
  },
  upNext: {
    marginTop: 28,
    backgroundColor: theme.colors.card,
    borderRadius: 12,
    borderWidth: 1,
    borderColor: theme.colors.border,
    padding: 14
  },
  panelTitle: {
    fontSize: 16,
    fontWeight: "700",
    color: theme.colors.text
  },
  panelBody: {
    fontSize: 14,
    color: theme.colors.textMuted,
    marginTop: 6,
    lineHeight: 20
  },
  rowButtons: {
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "space-between",
    marginBottom: 12
  },
  detailHeader: {
    flexDirection: "row",
    alignItems: "center",
    marginBottom: 14
  },
  detailHeaderText: {
    flex: 1,
    marginLeft: 8
  },
  adminTitle: {
    fontSize: 22,
    fontWeight: "700",
    color: theme.colors.text
  },
  statusPanel: {
    backgroundColor: theme.colors.card,
    borderRadius: 12,
    borderWidth: 1,
    borderColor: theme.colors.border,
    padding: 16,
    marginTop: 8
  },
  trackRow: {
    flexDirection: "row",
    alignItems: "center",
    backgroundColor: theme.colors.card,
    borderRadius: 10,
    borderWidth: 1,
    borderColor: theme.colors.border,
    paddingHorizontal: 12,
    paddingVertical: 10,
    marginBottom: 8
  },
  trackRowActive: {
    borderColor: theme.colors.primary,
    backgroundColor: theme.colors.primarySoft
  },
  trackName: {
    fontSize: 15,
    fontWeight: "600",
    color: theme.colors.text
  },
  trackNameActive: {
    color: theme.colors.primary
  },
  trackMeta: {
    fontSize: 12,
    color: theme.colors.textMuted,
    marginTop: 2
  },
  trackStatusRow: {
    alignItems: "center",
    flexDirection: "row",
    gap: 4,
    marginTop: 3
  },
  trackStatusText: {
    fontSize: 11,
    color: theme.colors.successText,
    fontWeight: "600"
  },
  moreButton: {
    alignItems: "center",
    height: 34,
    justifyContent: "center",
    width: 34
  },
  playlistIcon: {
    alignItems: "center",
    backgroundColor: theme.colors.primarySoft,
    borderRadius: 11,
    height: 38,
    justifyContent: "center",
    width: 38
  },
  playlistsSectionLabel: {
    fontSize: 11,
    fontWeight: "900",
    letterSpacing: 0.8,
    color: theme.colors.textSecondary,
    marginTop: 14,
    marginBottom: 4
  },
  playlistsEmpty: {
    alignItems: "center",
    gap: 6,
    paddingVertical: 36
  },
  playlistsEmptyTitle: {
    fontSize: 16,
    fontWeight: "800",
    color: theme.colors.text,
    marginTop: 6
  },
  playlistsEmptyBody: {
    fontSize: 13,
    color: theme.colors.textMuted,
    textAlign: "center",
    marginBottom: 10
  },
  position: {
    width: 24,
    fontSize: 13,
    fontWeight: "700",
    color: theme.colors.textFaint
  },
  userInfo: {
    flex: 1,
    paddingHorizontal: 8
  },
  iconButton: {
    padding: 6
  },
  cardMeta: {
    fontSize: 12,
    color: theme.colors.textFaint,
    textAlign: "center",
    marginTop: 12
  },
  primaryButton: {
    backgroundColor: theme.colors.primary,
    borderRadius: 10,
    paddingVertical: 12,
    paddingHorizontal: 18,
    alignItems: "center"
  },
  primaryText: {
    color: theme.colors.onAccent,
    fontSize: 15,
    fontWeight: "700"
  },
  secondaryButton: {
    backgroundColor: theme.colors.card,
    borderRadius: 10,
    borderWidth: 1,
    borderColor: theme.colors.border,
    paddingVertical: 12,
    paddingHorizontal: 18,
    alignItems: "center"
  },
  secondaryText: {
    color: theme.colors.primary,
    fontSize: 15,
    fontWeight: "600"
  },
  smallButton: {
    paddingVertical: 8,
    paddingHorizontal: 14
  },
  disabled: {
    opacity: 0.5
  },
  pressed: {
    opacity: 0.7
  },
  modalOverlay: {
    flex: 1,
    backgroundColor: theme.colors.scrim,
    justifyContent: "center",
    padding: 24
  },
  modalCard: {
    backgroundColor: theme.colors.card,
    borderRadius: 16,
    padding: 20
  },
  pickerCard: {
    maxHeight: "75%"
  },
  pickerList: {
    marginTop: 8,
    marginBottom: 4
  },
  pickerRow: {
    flexDirection: "row",
    alignItems: "center",
    paddingVertical: 8,
    borderBottomWidth: 1,
    borderBottomColor: theme.colors.border
  },
  reorderButtons: {
    flexDirection: "row",
    alignItems: "center"
  },
  searchRow: {
    gap: 10,
    marginBottom: 12
  },
  searchBox: {
    alignItems: "center",
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: 10,
    borderWidth: 1,
    flexDirection: "row",
    gap: 8,
    paddingHorizontal: 12
  },
  searchInput: {
    color: theme.colors.text,
    flex: 1,
    fontSize: 15,
    paddingVertical: 10
  },
  searchClear: {
    padding: 4
  },
  filterChips: {
    flexDirection: "row",
    gap: 8
  },
  filterScroll: {
    flexGrow: 0,
    marginBottom: 8
  },
  filterChip: {
    alignItems: "center",
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: 16,
    borderWidth: 1,
    flexDirection: "row",
    gap: 5,
    paddingHorizontal: 14,
    paddingVertical: 6
  },
  filterChipActive: {
    backgroundColor: theme.colors.primarySoft,
    borderColor: theme.colors.primary
  },
  filterChipText: {
    color: theme.colors.textMuted,
    fontSize: 13,
    fontWeight: "700"
  },
  filterChipTextActive: {
    color: theme.colors.primary
  },
  pickerName: {
    fontSize: 15,
    fontWeight: "600",
    color: theme.colors.text
  },
  pickerMeta: {
    fontSize: 12,
    color: theme.colors.textMuted,
    marginTop: 1
  },
  modalTitle: {
    fontSize: 18,
    fontWeight: "700",
    color: theme.colors.text,
    marginBottom: 12
  },
  input: {
    borderWidth: 1,
    borderColor: theme.colors.border,
    borderRadius: 10,
    paddingHorizontal: 14,
    paddingVertical: 12,
    fontSize: 15,
    color: theme.colors.text,
    backgroundColor: theme.colors.input,
    marginBottom: 14
  }
  });
};
