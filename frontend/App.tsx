import { Ionicons } from "@expo/vector-icons";
import { createBottomTabNavigator } from "@react-navigation/bottom-tabs";
import { NavigationContainer, useNavigation } from "@react-navigation/native";
import { useEvent } from "expo";
import * as DocumentPicker from "expo-document-picker";
import { File, Paths } from "expo-file-system";
import * as ImagePicker from "expo-image-picker";
import * as MediaLibrary from "expo-media-library";
import * as Sharing from "expo-sharing";
import { StatusBar } from "expo-status-bar";
import { useVideoPlayer, VideoView } from "expo-video";
import { useEffect, useMemo, useRef, useState } from "react";
import {
  ActivityIndicator,
  Alert,
  DimensionValue,
  GestureResponderEvent,
  Image,
  ImageSourcePropType,
  KeyboardAvoidingView,
  Linking,
  Modal,
  PanResponder,
  Platform,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Switch,
  Text,
  TextInput,
  useWindowDimensions,
  View
} from "react-native";
import { SafeAreaProvider, SafeAreaView, useSafeAreaInsets } from "react-native-safe-area-context";

import {
  addAlbumPhoto,
  Album,
  AlbumDetail,
  AlbumPhoto,
  AuthUser,
  BackedUpFile,
  BackupJob,
  BackupJobWithItems,
  createAlbum,
  createBackup,
  createFolder,
  deleteAlbum,
  deleteFile,
  deleteFolder,
  deleteUser,
  DrivesResult,
  ProtectionSummary,
  fileContentUrl,
  fileThumbnailUrl,
  Folder,
  getAlbum,
  getBackup,
  getBootstrapState,
  getDrives,
  getProtection,
  verifyAllCopies,
  getFileHash,
  listAlbums,
  listBackups,
  listFiles,
  listFolders,
  listUsers,
  login,
  logout,
  me,
  moveFile,
  register,
  removeAlbumPhoto,
  renameAlbum,
  renameFile,
  renameFolder,
  resetUserData,
  setDriveMode,
  setFavorite,
  updateUser,
  uploadFile
} from "./src/api";
import { MiniPlayerProvider, MusicScreen, useMiniPlayer } from "./src/music";
import {
  clearToken,
  getSavedTileMode,
  getSavedTileScale,
  getSavedToken,
  saveTileMode,
  saveTileScale,
  saveToken
} from "./src/storage";
import {
  Theme,
  ThemeColors,
  ThemeProvider,
  themeList,
  useTheme,
  useThemeStyles
} from "./src/theme";
import {
  DEFAULT_SYNC_SETTINGS,
  SyncSettings,
  getLastSyncStart,
  isSyncDue,
  loadSyncSettings,
  loadUploadedUris,
  markUploaded,
  saveSyncSettings,
  setLastSyncStart
} from "./src/sync";

type Mode = "loading" | "register" | "login" | "main";

type TypeStat = {
  key: string;
  label: string;
  icon: React.ComponentProps<typeof Ionicons>["name"];
  color: string;
  count: number;
  bytes: number;
};

// fileTypeStats buckets backed-up files into Photos / Music / Documents so
// the dashboard can show where the storage actually went.
function fileTypeStats(files: BackedUpFile[], colors: Pick<ThemeColors, "primary" | "warning" | "textMuted">) {
  const buckets: { key: string; label: string; icon: TypeStat["icon"]; color: string }[] = [
    { key: "image", label: "Photos", icon: "images", color: colors.primary },
    { key: "audio", label: "Music", icon: "musical-notes", color: colors.warning },
    { key: "other", label: "Documents", icon: "document-text", color: colors.textMuted }
  ];
  return buckets.map((bucket) => {
    const list = files.filter((file) =>
      bucket.key === "image"
        ? file.contentType.startsWith("image/")
        : bucket.key === "audio"
          ? file.contentType.startsWith("audio/")
          : !file.contentType.startsWith("image/") && !file.contentType.startsWith("audio/")
    );
    return {
      ...bucket,
      count: list.length,
      bytes: list.reduce((sum, file) => sum + file.size, 0)
    };
  });
}

export default function App() {
  return (
    <SafeAreaProvider>
      <ThemeProvider>
        <MiniPlayerProvider>
          <AppContent />
        </MiniPlayerProvider>
      </ThemeProvider>
    </SafeAreaProvider>
  );
}

function AppContent() {
  const { styles, theme } = useThemeStyles(createStyles);
  const [mode, setMode] = useState<Mode>("loading");
  const [token, setToken] = useState<string | null>(null);
  const [user, setUser] = useState<AuthUser | null>(null);

  // Gallery tile layout is shared between the Gallery (pinch to resize) and
  // Settings (Normal/Random toggle): Normal keeps a uniform grid, Random mixes
  // long/big/small tiles. Both persist across restarts.
  const [tileMode, setTileModeState] = useState<TileMode>("normal");
  const [tileScale, setTileScaleState] = useState(1);

  useEffect(() => {
    getSavedTileMode().then((value) => {
      if (value === "normal" || value === "random") {
        setTileModeState(value);
      }
    });
    getSavedTileScale().then((value) => {
      const parsed = parseFloat(value ?? "");
      if (isFinite(parsed)) {
        setTileScaleState(clamp(parsed, MIN_TILE_SCALE, MAX_TILE_SCALE));
      }
    });
  }, []);

  function setTileMode(mode: TileMode) {
    setTileModeState(mode);
    saveTileMode(mode);
  }

  function setTileScale(next: number) {
    const clamped = clamp(next, MIN_TILE_SCALE, MAX_TILE_SCALE);
    setTileScaleState(clamped);
    saveTileScale(String(clamped));
  }

  useEffect(() => {
    bootstrap();
  }, []);

  async function bootstrap() {
    try {
      const savedToken = await getSavedToken();
      if (savedToken) {
        const response = await me(savedToken);
        setToken(savedToken);
        setUser(response.user);
        setMode("main");
        return;
      }

      const state = await getBootstrapState();
      setMode(state.needsAdmin ? "register" : "login");
    } catch (error) {
      await clearToken();
      setMode("login");
    }
  }

  async function handleLogin(username: string, password: string) {
    const response = await login(username, password);
    await saveToken(response.token);
    setToken(response.token);
    setUser(response.user);
    setMode("main");
  }

  async function handleRegister(username: string, password: string) {
    await register(username, password, token);
    const response = await login(username, password);
    await saveToken(response.token);
    setToken(response.token);
    setUser(response.user);
    setMode("main");
  }

  async function handleLogout() {
    if (token) {
      await logout(token);
    }
    await clearToken();
    setToken(null);
    setUser(null);
    setMode("login");
  }

  return (
    <>
      <StatusBar style={theme.dark ? "light" : "dark"} />
      {mode === "loading" ? (
        <SafeAreaView style={styles.safeArea}>
          <View style={styles.center}>
            <ActivityIndicator size="large" color={theme.colors.primary} />
          </View>
        </SafeAreaView>
      ) : mode === "main" && user && token ? (
        <NavigationContainer>
          <MainTabs
            onLogout={handleLogout}
            setTileMode={setTileMode}
            setTileScale={setTileScale}
            tileMode={tileMode}
            tileScale={tileScale}
            token={token}
            user={user}
          />
        </NavigationContainer>
      ) : (
        <SafeAreaView style={styles.safeArea}>
          <AuthScreen
            mode={mode === "register" ? "register" : "login"}
            onSubmit={mode === "register" ? handleRegister : handleLogin}
            onToggle={mode === "register" ? () => setMode("login") : undefined}
          />
        </SafeAreaView>
      )}
    </>
  );
}

function AuthScreen({
  mode,
  onSubmit,
  onToggle
}: {
  mode: "register" | "login";
  onSubmit: (username: string, password: string) => Promise<void>;
  onToggle?: () => void;
}) {
  const { styles, theme } = useThemeStyles(createStyles);
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [busy, setBusy] = useState(false);

  const isRegister = mode === "register";

  async function submit() {
    setBusy(true);
    try {
      await onSubmit(username.trim(), password);
    } catch (error) {
      Alert.alert("Authentication failed", error instanceof Error ? error.message : "Try again.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <KeyboardAvoidingView
      behavior={Platform.OS === "ios" ? "padding" : undefined}
      style={styles.authWrap}
    >
      <ScrollView contentContainerStyle={styles.authScroll} keyboardShouldPersistTaps="handled">
        <View style={styles.brandBlock}>
          <View style={styles.authDecorRing} />
          <View style={styles.authDecorRingSmall} />
          <View style={styles.logoBadge}>
            <View style={styles.logoBadgeAccent} />
            <Text style={styles.logoText}>B</Text>
          </View>
          <Text style={styles.brand}>BitBites</Text>
          <Text style={styles.subtitle}>
            {isRegister
              ? "Create the first admin account to secure this backup device."
              : "Welcome back — sign in to your backup device."}
          </Text>
        </View>

        <View style={styles.formCard}>
          <Text style={styles.label}>Username</Text>
          <TextInput
            autoCapitalize="none"
            autoCorrect={false}
            onChangeText={setUsername}
            placeholder="Your username"
            placeholderTextColor={theme.colors.textFaint}
            style={styles.input}
            value={username}
          />

          <Text style={styles.label}>Password</Text>
          <View style={styles.passwordRow}>
            <TextInput
              onChangeText={setPassword}
              placeholder={isRegister ? "At least 8 characters" : "Your password"}
              placeholderTextColor={theme.colors.textFaint}
              secureTextEntry={!showPassword}
              style={[styles.input, styles.passwordInput]}
              value={password}
            />
            <Pressable
              onPress={() => setShowPassword((visible) => !visible)}
              style={styles.eyeButton}
            >
              <Text style={styles.eyeText}>{showPassword ? "Hide" : "Show"}</Text>
            </Pressable>
          </View>

          <Pressable
            disabled={busy}
            onPress={submit}
            style={({ pressed }) => [styles.primaryButton, pressed && styles.pressed, busy && styles.disabled]}
          >
            <Text style={styles.primaryText}>
              {busy ? "Working..." : isRegister ? "Create Account" : "Log In"}
            </Text>
          </Pressable>

          {onToggle ? (
            <Pressable onPress={onToggle} style={styles.linkButton}>
              <Text style={styles.linkText}>I already have an account</Text>
            </Pressable>
          ) : null}
        </View>
      </ScrollView>
    </KeyboardAvoidingView>
  );
}

// ProtectionCard is the Home protection hero: a single clear statement of
// whether the user's data meets the configured copy policy, backed by the
// N/M verified-copies breakdown the backend computes from real hash checks.
function ProtectionCard({
  protection,
  isAdmin,
  onVerify,
  verifying
}: {
  protection: ProtectionSummary;
  isAdmin: boolean;
  onVerify: () => void;
  verifying: boolean;
}) {
  const { styles, theme } = useThemeStyles(createStyles);

  const status = protection.status;
  const color =
    status === "protected"
      ? theme.colors.success
      : status === "attention"
        ? theme.colors.warning
        : theme.colors.danger;
  const icon =
    status === "protected"
      ? ("shield-checkmark" as const)
      : status === "attention"
        ? ("shield-half" as const)
        : ("alert-circle" as const);
  const label =
    status === "protected"
      ? "Protected"
      : status === "attention"
        ? "Attention"
        : "Action required";
  const summary =
    status === "protected"
      ? "Every backed-up file has the required verified copies on healthy storage."
      : status === "attention"
        ? `${protection.degradedFiles} ${protection.degradedFiles === 1 ? "file has" : "files have"} fewer verified copies than required.`
        : `${protection.unprotectedFiles} ${protection.unprotectedFiles === 1 ? "file has" : "files have"} no verified copy.`;
  const lastVerified = protection.lastVerification
    ? new Date(protection.lastVerification).toLocaleString()
    : "never";
  const maxCount = Math.max(protection.totalFiles, 1);

  return (
    <View style={styles.statusPanel}>
      <View style={styles.protectionHeader}>
        <View style={styles.protectionTitleWrap}>
          <Text style={styles.panelTitle}>Protection</Text>
          <Text style={styles.protectionSubtitle}>
            {protection.copiesRequired > 1
              ? `${protection.copiesRequired} verified copies required · ${protection.mode}`
              : `Single verified copy · ${protection.mode}`}
          </Text>
        </View>
        <View style={[styles.protectionBadge, { backgroundColor: `${color}22` }]}>
          <Ionicons color={color} name={icon} size={14} />
          <Text style={[styles.protectionBadgeText, { color }]}>{label}</Text>
        </View>
      </View>

      <Text style={[styles.protectionBig, { color }]}>
        {protection.protectedFiles}/{protection.totalFiles} files protected
      </Text>
      <Text style={styles.panelBody}>{summary}</Text>

      <View style={styles.protectionBars}>
        {Array.from({ length: protection.copiesRequired + 1 }, (_, index) => index)
          .reverse()
          .map((copies) => {
            const count = protection.copiesVerified[copies] ?? 0;
            const isTop = copies === protection.copiesRequired;
            if (count === 0 && !isTop) {
              return null;
            }
            const barColor =
              copies >= protection.copiesRequired
                ? theme.colors.success
                : copies > 0
                  ? theme.colors.warning
                  : theme.colors.danger;
            return (
              <View key={copies} style={styles.protectionBarRow}>
                <Text style={[styles.protectionBarLabel, { color: barColor }]}>
                  {copies}/{protection.copiesRequired}
                </Text>
                <View style={styles.protectionBarTrack}>
                  <View
                    style={[
                      styles.protectionBarFill,
                      {
                        backgroundColor: barColor,
                        width: `${(count / maxCount) * 100}%`
                      }
                    ]}
                  />
                </View>
                <Text style={styles.protectionBarCount}>{count}</Text>
              </View>
            );
          })}
      </View>

      <View style={styles.protectionFooter}>
        <Text style={styles.hintText}>Last verified: {lastVerified}</Text>
        {isAdmin ? (
          <Pressable
            accessibilityLabel="Verify all copies"
            accessibilityRole="button"
            disabled={verifying}
            onPress={onVerify}
            style={({ pressed }) => [
              styles.secondaryButton,
              styles.smallButton,
              pressed && styles.pressed,
              verifying && styles.disabled
            ]}
          >
            <Text style={styles.secondaryText}>
              {verifying ? "Verifying..." : "Verify now"}
            </Text>
          </Pressable>
        ) : null}
      </View>
    </View>
  );
}

function DashboardScreen({
  user,
  token,
  onLogout
}: {
  user: AuthUser;
  token: string;
  onLogout: () => Promise<void>;
}) {
  const { styles, theme } = useThemeStyles(createStyles);
  const [busy, setBusy] = useState(false);
  const [drives, setDrives] = useState<DrivesResult | null>(null);
  const [drivesLoading, setDrivesLoading] = useState(true);
  const [protection, setProtection] = useState<ProtectionSummary | null>(null);
  const [protectionLoading, setProtectionLoading] = useState(true);
  const [verifying, setVerifying] = useState(false);
  const [storageUsed, setStorageUsed] = useState(0);
  const [fileCount, setFileCount] = useState(0);
  const [allFiles, setAllFiles] = useState<BackedUpFile[]>([]);
  const [jobs, setJobs] = useState<BackupJob[]>([]);
  const [jobsLoading, setJobsLoading] = useState(true);
  const [creating, setCreating] = useState(false);
  const [selectedJob, setSelectedJob] = useState<BackupJobWithItems | null>(null);
  const navigation = useNavigation<any>();
  const [syncSettings, setSyncSettings] = useState<SyncSettings>(DEFAULT_SYNC_SETTINGS);

  useEffect(() => {
    loadSyncSettings()
      .then(setSyncSettings)
      .catch(() => {
        // Defaults apply when storage is unavailable.
      });
  }, []);

  useEffect(() => {
    let cancelled = false;
    Promise.all([getDrives(token), getProtection(token), listFiles(token), listBackups(token)])
      .then(([driveResult, protectionResult, filesResult, backupsResult]) => {
        if (cancelled) {
          return;
        }
        setDrives(driveResult);
        setProtection(protectionResult.protection);
        const files = filesResult.files ?? [];
        setAllFiles(files);
        setStorageUsed(files.reduce((sum, file) => sum + file.size, 0));
        setFileCount(files.length);
        setJobs(backupsResult.jobs ?? []);
      })
      .catch((error) =>
        Alert.alert(
          "Could not load dashboard",
          error instanceof Error ? error.message : "Try again."
        )
      )
      .finally(() => {
        if (!cancelled) {
          setDrivesLoading(false);
          setProtectionLoading(false);
          setJobsLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [token]);

  async function refreshJobs() {
    const response = await listBackups(token);
    setJobs(response.jobs ?? []);
  }

  // reloadAll refreshes every dashboard dataset; used by pull-to-refresh and
  // the hero's Scan quick action.
  async function reloadAll() {
    const [driveResult, protectionResult, filesResult, backupsResult] = await Promise.all([
      getDrives(token),
      getProtection(token),
      listFiles(token),
      listBackups(token)
    ]);
    setDrives(driveResult);
    setProtection(protectionResult.protection);
    const files = filesResult.files ?? [];
    setAllFiles(files);
    setStorageUsed(files.reduce((sum, file) => sum + file.size, 0));
    setFileCount(files.length);
    setJobs(backupsResult.jobs ?? []);
  }

  // runVerification queues a full integrity re-check of every file copy. The
  // backend worker hashes in the background; a follow-up fetch shortly after
  // picks up any files already re-verified.
  async function runVerification() {
    setVerifying(true);
    try {
      const result = await verifyAllCopies(token);
      setProtection(result.protection);
      setTimeout(async () => {
        try {
          const refreshed = await getProtection(token);
          setProtection(refreshed.protection);
        } catch {
          // Keep the last-known status.
        }
      }, 3000);
    } catch (error) {
      Alert.alert(
        "Could not start verification",
        error instanceof Error ? error.message : "Try again."
      );
    } finally {
      setVerifying(false);
    }
  }

  async function startBackup() {
    setCreating(true);
    try {
      // Back up every stored file: the worker verifies each against its
      // SHA-256 digest, so a completed job means the stored bytes are intact.
      const filesResponse = await listFiles(token);
      const items = (filesResponse.files ?? []).map((file) => ({
        name: file.name,
        size: file.size,
        fileId: file.id
      }));
      if (items.length === 0) {
        Alert.alert("Nothing to back up", "Upload some photos first, then start a backup.");
        return;
      }
      await createBackup(token, `Backup ${new Date().toLocaleString()}`, items);
      await refreshJobs();
    } catch (error) {
      Alert.alert("Could not start backup", error instanceof Error ? error.message : "Try again.");
    } finally {
      setCreating(false);
    }
  }

  async function openJob(job: BackupJob) {
    try {
      const detail = await getBackup(token, job.id);
      setSelectedJob(detail);
    } catch (error) {
      Alert.alert("Could not load backup", error instanceof Error ? error.message : "Try again.");
    }
  }

  function jobStatusColor(status: string) {
    switch (status) {
      case "completed":
        return theme.colors.success;
      case "failed":
        return theme.colors.danger;
      case "running":
      case "queued":
        return theme.colors.primary;
      default:
        return theme.colors.textMuted;
    }
  }

  function progressLabel(job: BackupJob) {
    const { total, completed, failed } = job.counts;
    if (total === 0) {
      return "No items";
    }
    return `${completed}/${total} done${failed > 0 ? ` · ${failed} failed` : ""}`;
  }

  async function submitLogout() {
    setBusy(true);
    try {
      await onLogout();
    } catch (error) {
      Alert.alert("Logout failed", error instanceof Error ? error.message : "Try again.");
    } finally {
      setBusy(false);
    }
  }

  const quotaBytes = user.storageQuotaMB > 0 ? user.storageQuotaMB * 1024 * 1024 : 0;
  const usedFraction = quotaBytes > 0 ? Math.min(storageUsed / quotaBytes, 1) : 0;
  const percentUsed = Math.round(usedFraction * 100);
  const nearFull = quotaBytes > 0 && usedFraction >= 0.9;
  const typeStats = fileTypeStats(allFiles, theme.colors);

  const todayKey = new Date().toDateString();
  const backedUpToday = allFiles.filter(
    (file) => new Date(file.createdAt).toDateString() === todayKey
  ).length;
  const quotaLabel = quotaBytes > 0 ? formatBytes(quotaBytes) : "unlimited";
  const allDrivesOnline = drives ? drives.drives.every((drive) => drive.online) : false;
  const recentJobs = jobs.slice(0, 3);

  const quickActions: {
    label: string;
    icon: React.ComponentProps<typeof Ionicons>["name"];
    onPress: () => void;
  }[] = [
    { label: "Gallery", icon: "images", onPress: () => navigation.navigate("Gallery") },
    { label: "Upload", icon: "cloud-upload", onPress: () => navigation.navigate("Documents") },
    { label: "Music", icon: "musical-notes", onPress: () => navigation.navigate("Music") },
    {
      label: "Scan",
      icon: "scan",
      onPress: () => {
        reloadAll().catch((error) =>
          Alert.alert("Could not scan", error instanceof Error ? error.message : "Try again.")
        );
      }
    }
  ];

  const waveHeights = [8, 18, 12, 28, 17, 34, 22, 29, 13, 25, 9, 20];

  return (
    <View style={styles.galleryRoot}>
      <ScrollView
        contentContainerStyle={styles.galleryContent}
        refreshControl={
          <RefreshControl
            onRefresh={() => {
              reloadAll().catch((error) =>
                Alert.alert("Refresh failed", error instanceof Error ? error.message : "Try again.")
              );
            }}
            refreshing={drivesLoading || jobsLoading}
            tintColor={theme.colors.primary}
          />
        }
        style={styles.galleryScroll}
      >
        <View style={styles.dashGreeting}>
          <Text style={styles.dashGreetingName}>Hi {user.username},</Text>
          <Text style={styles.dashGreetingSub}>Your memories are safe 🌿</Text>
        </View>

        <View style={styles.heroCard}>
          <View style={styles.heroGlow} />
          <View style={styles.heroRing} />
          <View style={styles.heroRingSmall} />
          <View style={styles.heroContent}>
            <View style={styles.heroStatusPill}>
              <View style={styles.heroStatusDot} />
              <Text style={styles.heroStatusText}>DEVICE ONLINE</Text>
            </View>
            <Text style={styles.heroTitle}>
              Your digital life.{"\n"}Always backed up.
            </Text>
            <Text style={styles.heroBody}>
              BitBites is protecting your photos, documents and music automatically.
            </Text>
            <Pressable
              disabled={creating}
              onPress={startBackup}
              style={({ pressed }) => [
                styles.heroButton,
                pressed && styles.pressed,
                creating && styles.disabled
              ]}
            >
              <Text style={styles.heroButtonText}>
                {creating ? "Backing up..." : "☁ Back up now"}
              </Text>
            </Pressable>
          </View>
          <View style={styles.heroDevice}>
            <Text style={styles.heroDeviceLabel}>BITBITES</Text>
            <View style={styles.heroDeviceLine}>
              <View style={styles.heroDeviceFill} />
            </View>
            <View style={styles.heroDeviceDot} />
          </View>
          <View style={styles.heroWave}>
            {waveHeights.map((height, index) => (
              <View key={index} style={[styles.heroWaveBar, { height }]} />
            ))}
          </View>
        </View>

        <View style={styles.metricsRow}>
          <View style={styles.metricCard}>
            <View style={styles.metricTitleRow}>
              <Text style={styles.metricTitle}>BACKED UP TODAY</Text>
              <Text style={styles.metricLive}>● LIVE</Text>
            </View>
            <Text style={styles.metricValue}>{backedUpToday}</Text>
            <Text style={styles.metricSub}>files protected today</Text>
            <View style={styles.tinyBar}>
              <View
                style={[
                  styles.tinyBarFill,
                  { width: backedUpToday > 0 ? "67%" : "3%" }
                ]}
              />
            </View>
          </View>
          <View style={[styles.metricCard, styles.metricCardStorage]}>
            <View>
              <View style={styles.metricTitleRow}>
                <Text style={styles.metricTitle}>STORAGE</Text>
              </View>
              <Text style={styles.metricValue}>{formatBytes(storageUsed)}</Text>
              <Text style={styles.metricSub}>of {quotaLabel} used</Text>
            </View>
            <View style={styles.ring}>
              <View style={styles.ringInner}>
                <Text style={styles.ringText}>{percentUsed}%</Text>
              </View>
            </View>
          </View>
        </View>

        <View style={styles.quickRow}>
          {quickActions.map((action) => (
            <Pressable
              key={action.label}
              onPress={action.onPress}
              style={({ pressed }) => [styles.quickCard, pressed && styles.pressed]}
            >
              <View style={styles.quickIcon}>
                <Ionicons color={theme.colors.primary} name={action.icon} size={16} />
              </View>
              <Text style={styles.quickLabel}>{action.label}</Text>
            </Pressable>
          ))}
        </View>

        <View style={styles.dashSection}>
          <Text style={styles.dashSectionTitle}>Recent activity</Text>
          <Text style={styles.dashSectionLink}>View all</Text>
        </View>
        <View style={styles.activityCard}>
          {jobsLoading ? (
            <ActivityIndicator color={theme.colors.primary} style={styles.userLoading} />
          ) : recentJobs.length === 0 ? (
            <View style={styles.activityRow}>
              <View style={styles.activityIcon}>
                <Ionicons color={theme.colors.primary} name="cloud-upload" size={16} />
              </View>
              <View style={styles.activityTextWrap}>
                <Text style={styles.activityTitle}>No backups yet</Text>
                <Text style={styles.activitySub}>Tap “Back up now” to protect your files.</Text>
              </View>
            </View>
          ) : (
            recentJobs.map((job, index) => (
              <View
                key={job.id}
                style={[
                  styles.activityRow,
                  index === recentJobs.length - 1 && styles.activityRowLast
                ]}
              >
                <View style={styles.activityIcon}>
                  <Ionicons
                    color={
                      job.status === "completed"
                        ? theme.colors.success
                        : job.status === "failed"
                          ? theme.colors.danger
                          : theme.colors.primary
                    }
                    name={
                      job.status === "completed"
                        ? "checkmark-done"
                        : job.status === "failed"
                          ? "alert-circle"
                          : "sync"
                    }
                    size={16}
                  />
                </View>
                <View style={styles.activityTextWrap}>
                  <Text numberOfLines={1} style={styles.activityTitle}>
                    {job.name}
                  </Text>
                  <Text style={styles.activitySub}>
                    {new Date(job.createdAt).toLocaleString()} · {progressLabel(job)}
                  </Text>
                </View>
                {job.status === "completed" ? (
                  <Text style={styles.activityDone}>✓</Text>
                ) : (
                  <Text style={[styles.activityStatus, { color: jobStatusColor(job.status) }]}>
                    {job.status}
                  </Text>
                )}
              </View>
            ))
          )}
        </View>

        <View style={styles.dashSection}>
          <Text style={styles.dashSectionTitle}>Device health</Text>
          {drives && allDrivesOnline ? <Text style={styles.dashSectionLink}>Healthy</Text> : null}
        </View>
        <View style={styles.activityCard}>
          <View style={styles.activityRow}>
            <View style={styles.activityIcon}>
              <Ionicons color={theme.colors.primary} name="hardware-chip" size={16} />
            </View>
            <View style={styles.activityTextWrap}>
              <Text style={styles.activityTitle}>Storage drive</Text>
              <Text style={styles.activitySub}>
                {drives
                  ? `${drives.drives.length} ${drives.drives.length === 1 ? "drive" : "drives"} connected`
                  : "Loading drives…"}
              </Text>
            </View>
            <Text style={[styles.activityDone, drives && !allDrivesOnline && styles.activityWarn]}>
              {drives ? (allDrivesOnline ? "●" : "○") : ""}
            </Text>
          </View>
          <View style={[styles.activityRow, styles.activityRowLast]}>
            <View style={styles.activityIcon}>
              <Ionicons color={theme.colors.primary} name="sync" size={16} />
            </View>
            <View style={styles.activityTextWrap}>
              <Text style={styles.activityTitle}>Automatic backup</Text>
              <Text style={styles.activitySub}>
                {syncSettings.enabled
                  ? `Every ${syncSettings.intervalMinutes} minutes`
                  : "Off"}
              </Text>
            </View>
            <Text style={[styles.activityDone, !syncSettings.enabled && styles.activityWarn]}>
              {syncSettings.enabled ? "ON" : "OFF"}
            </Text>
          </View>
        </View>

      {protectionLoading ? (
        <ActivityIndicator color={theme.colors.primary} style={styles.userLoading} />
      ) : protection ? (
        <ProtectionCard
          protection={protection}
          isAdmin={user.isAdmin}
          onVerify={runVerification}
          verifying={verifying}
        />
      ) : null}

      <View style={styles.statusPanel}>
        <View style={styles.storageHeader}>
          <Text style={styles.panelTitle}>RAID mechanism</Text>
          {drives ? (
            <Text style={styles.storagePercent}>
              {drives.mode === "mirror" ? "Mirror" : "Independent"}
            </Text>
          ) : null}
        </View>
        <Text style={styles.panelBody}>
          {drives?.mode === "mirror"
            ? "Every upload is written to every drive, so either card can serve the stored bytes (RAID 1-style redundancy)."
            : drives?.mode === "independent"
              ? "Uploads are spread across the drives for maximum capacity (JBOD-style, no redundancy)."
              : "Storage mode is loading…"}
        </Text>
        {drivesLoading ? (
          <ActivityIndicator color={theme.colors.primary} style={styles.userLoading} />
        ) : drives ? (
          drives.drives.map((drive) => (
            <View key={drive.id} style={styles.driveRow}>
              <View style={styles.userInfo}>
                <Text style={styles.userName}>Drive {drive.id}</Text>
                <Text numberOfLines={1} style={styles.userRole}>{drive.path}</Text>
              </View>
              <View
                style={[
                  styles.driveStatus,
                  drive.online ? styles.driveOnline : styles.driveOffline
                ]}
              >
                <Text
                  style={[
                    styles.driveStatusText,
                    drive.online
                      ? styles.driveStatusTextOnline
                      : styles.driveStatusTextOffline
                  ]}
                >
                  {drive.online ? "Online" : "Offline"}
                </Text>
              </View>
            </View>
          ))
        ) : null}
      </View>

      <View style={styles.statusPanel}>
        <View style={styles.storageHeader}>
          <Text style={styles.panelTitle}>Memory details</Text>
          <Text style={styles.storagePercent}>{quotaBytes > 0 ? `${percentUsed}%` : ""}</Text>
        </View>
        <View style={styles.storageBarTrack}>
          <View
            style={[
              styles.storageBarFill,
              { width: `${Math.max(usedFraction * 100, storageUsed > 0 ? 2 : 0)}%` },
              nearFull && styles.storageBarFillFull
            ]}
          />
        </View>
        <Text style={styles.storageCaption}>
          {quotaBytes > 0
            ? `${formatBytes(storageUsed)} of ${formatBytes(quotaBytes)} used`
            : `${formatBytes(storageUsed)} used · unlimited quota`}
        </Text>
        <Text style={styles.homeMeta}>
          {drives
            ? `${drives.drives.length} storage ${drives.drives.length === 1 ? "drive" : "drives"}`
            : "Storage drives unknown"}{" "}
          · {fileCount} backed-up {fileCount === 1 ? "file" : "files"}
        </Text>
      </View>

      <View style={styles.statusPanel}>
        <Text style={styles.panelTitle}>Storage by type</Text>
        {typeStats.map((stat) => (
          <View key={stat.key} style={styles.typeStatRow}>
            <Ionicons color={stat.color} name={stat.icon} size={18} />
            <Text style={styles.typeStatLabel}>{stat.label}</Text>
            <Text style={styles.typeStatCount}>
              {stat.count} {stat.count === 1 ? "file" : "files"}
            </Text>
            <View style={styles.typeStatBar}>
              <View
                style={[
                  styles.typeStatFill,
                  {
                    backgroundColor: stat.color,
                    width: `${
                      storageUsed > 0 ? Math.max((stat.bytes / storageUsed) * 100, stat.bytes > 0 ? 2 : 0) : 0
                    }%`
                  }
                ]}
              />
            </View>
            <Text style={styles.typeStatBytes}>{formatBytes(stat.bytes)}</Text>
          </View>
        ))}
      </View>

      <View style={styles.statusPanel}>
        <Text style={styles.panelTitle}>Backup jobs ({jobs.length})</Text>
        {jobsLoading ? (
          <ActivityIndicator color={theme.colors.primary} style={styles.userLoading} />
        ) : jobs.length === 0 ? (
          <Text style={styles.panelBody}>
            No backup jobs yet. Tap “Back up now” to verify your stored files.
          </Text>
        ) : (
          jobs.map((job) => (
            <Pressable
              key={job.id}
              onPress={() => openJob(job)}
              style={({ pressed }) => [styles.jobRow, pressed && styles.pressed]}
            >
              <View style={styles.userInfo}>
                <Text numberOfLines={1} style={styles.userName}>{job.name}</Text>
                <Text style={styles.userRole}>
                  {new Date(job.createdAt).toLocaleString()} · {progressLabel(job)}
                </Text>
              </View>
              <View style={styles.jobBadge}>
                <Text style={[styles.jobBadgeText, { color: jobStatusColor(job.status) }]}>
                  {job.status}
                </Text>
              </View>
            </Pressable>
          ))
        )}
      </View>

      <Pressable
        disabled={busy}
        onPress={submitLogout}
        style={({ pressed }) => [styles.secondaryButton, pressed && styles.pressed, busy && styles.disabled]}
      >
        <Text style={styles.secondaryText}>{busy ? "Logging out..." : "Log Out"}</Text>
      </Pressable>
      </ScrollView>

      <Modal
        animationType="slide"
        onRequestClose={() => setSelectedJob(null)}
        transparent
        visible={selectedJob !== null}
      >
        <KeyboardAvoidingView
          behavior={Platform.OS === "ios" ? "padding" : undefined}
          style={styles.modalOverlay}
        >
          <View style={[styles.modalCard, styles.jobModalCard]}>
            <Text style={styles.modalTitle}>{selectedJob?.job.name}</Text>
            <Text style={styles.hintText}>
              Status: {selectedJob?.job.status} ·{" "}
              {progressLabel(
                selectedJob?.job ??
                  ({ counts: { total: 0, pending: 0, processing: 0, completed: 0, failed: 0 } } as BackupJob)
              )}
            </Text>
            <ScrollView style={styles.jobItemList}>
              {(selectedJob?.items ?? []).map((item) => (
                <View key={item.id} style={styles.jobItemRow}>
                  <View style={styles.userInfo}>
                    <Text numberOfLines={1} style={styles.userName}>{item.name}</Text>
                    {item.error ? <Text style={styles.jobItemError}>{item.error}</Text> : null}
                  </View>
                  <Text style={[styles.jobItemStatus, { color: jobStatusColor(item.status) }]}>
                    {item.status}
                  </Text>
                </View>
              ))}
            </ScrollView>
            <Pressable
              onPress={() => setSelectedJob(null)}
              style={({ pressed }) => [styles.secondaryButton, pressed && styles.pressed]}
            >
              <Text style={styles.secondaryText}>Close</Text>
            </Pressable>
          </View>
        </KeyboardAvoidingView>
      </Modal>
    </View>
  );
}

// runSyncWindow uploads every local photo that is not yet backed up, for up to
// durationMs, returning how many uploads completed. Called by the foreground
// sync scheduler while the app is open.
async function runSyncWindow(token: string, durationMs: number) {
  const deadline = Date.now() + durationMs;
  const [photos, uploaded] = await Promise.all([collectLocalPhotos(), loadUploadedUris()]);
  const uploadedSet = new Set(uploaded);
  const pending = photos.filter((photo) => !uploadedSet.has(photo.uri));

  let done = 0;
  for (const photo of pending) {
    if (Date.now() >= deadline) {
      break;
    }
    try {
      const uri = await uploadableUri(photo);
      await uploadFile(token, {
        uri,
        name: photo.fileName,
        mimeType: photo.mimeType
      });
      await markUploaded(photo.uri);
      done += 1;
    } catch {
      // Skip photos that fail to upload and keep going; the next sync window
      // will retry them.
    }
  }
  return done;
}

// useSyncScheduler runs the foreground sync loop while the app is open: it
// checks the configured schedule every 30 seconds, and when a window is due it
// uploads not-yet-backed-up photos for the configured duration. Background
// execution is a future enhancement (expo-background-task); in Expo Go the
// app must be open for sync to run.
function useSyncScheduler(token: string) {
  const busyRef = useRef(false);

  useEffect(() => {
    let cancelled = false;

    async function tick() {
      if (cancelled || busyRef.current) {
        return;
      }
      const settings = await loadSyncSettings();
      if (!(await isSyncDue(settings))) {
        return;
      }
      busyRef.current = true;
      try {
        await setLastSyncStart(Date.now());
        await runSyncWindow(token, settings.durationMinutes * 60 * 1000);
      } catch (error) {
        console.warn("sync window failed", error);
      } finally {
        busyRef.current = false;
      }
    }

    tick();
    const timer = setInterval(tick, 30_000);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [token]);
}

const Tab = createBottomTabNavigator();

// The tab navigator hides its header, so screens otherwise draw under the
// status bar (clock, battery, network indicators). ScreenShell applies the top
// safe-area inset so content starts below the system UI.
function ScreenShell({ children }: { children: React.ReactNode }) {
  const { styles } = useThemeStyles(createStyles);
  return <SafeAreaView edges={["top"]} style={styles.safeArea}>{children}</SafeAreaView>;
}

// MiniPlayerBar is the floating "now playing" bar from the design reference: a
// dark pill that sits above the tab bar and lets the user pause/skip the
// current track from any screen. It appears once a track is playing and hides
// when playback stops.
function MiniPlayerBar() {
  const { state, controls } = useMiniPlayer();
  const navigation = useNavigation<any>();
  const insets = useSafeAreaInsets();
  const { styles } = useThemeStyles(createStyles);

  if (!state.track) {
    return null;
  }

  return (
    <View style={[styles.miniPlayerWrap, { bottom: 64 + insets.bottom + 10 }]}>
      <Pressable
        accessibilityLabel="Open music player"
        accessibilityRole="button"
        onPress={() => navigation.navigate("Music")}
        style={({ pressed }) => [styles.miniPlayer, pressed && styles.pressed]}
      >
        <View style={styles.miniPlayerArt}>
          <Ionicons name="musical-note" color="#FFFFFF" size={18} />
        </View>
        <View style={styles.miniPlayerInfo}>
          <Text numberOfLines={1} style={styles.miniPlayerTitle}>
            {state.track.title || state.track.name}
          </Text>
          <Text numberOfLines={1} style={styles.miniPlayerSub}>
            {state.track.artist || state.queueTitle || "BitBites music"}
          </Text>
        </View>
        <Pressable
          accessibilityLabel={state.playing ? "Pause" : "Play"}
          accessibilityRole="button"
          hitSlop={8}
          onPress={() => controls?.toggle()}
          style={({ pressed }) => [styles.miniPlayerButton, pressed && styles.pressed]}
        >
          <Ionicons name={state.playing ? "pause" : "play"} color="#FFFFFF" size={20} />
        </Pressable>
        <Pressable
          accessibilityLabel="Next track"
          accessibilityRole="button"
          hitSlop={8}
          onPress={() => controls?.next()}
          style={({ pressed }) => [styles.miniPlayerButton, pressed && styles.pressed]}
        >
          <Ionicons name="play-skip-forward" color="#FFFFFF" size={18} />
        </Pressable>
      </Pressable>
    </View>
  );
}

// TabIcon renders the tab-bar glyph inside a soft rounded pill when the tab is
// active, matching the BitBites mobile design language.
function TabIcon({
  color,
  focused,
  name
}: {
  color: string;
  focused: boolean;
  name: React.ComponentProps<typeof Ionicons>["name"];
}) {
  const { theme } = useTheme();
  return (
    <View
      style={[
        {
          alignItems: "center",
          borderRadius: 10,
          height: 30,
          justifyContent: "center",
          width: 30
        },
        focused && { backgroundColor: theme.colors.primarySoft }
      ]}
    >
      <Ionicons name={name} color={color} size={focused ? 19 : 21} />
    </View>
  );
}

function MainTabs({
  onLogout,
  setTileMode,
  setTileScale,
  tileMode,
  tileScale,
  token,
  user
}: {
  onLogout: () => Promise<void>;
  setTileMode: (mode: TileMode) => void;
  setTileScale: (scale: number) => void;
  tileMode: TileMode;
  tileScale: number;
  token: string;
  user: AuthUser;
}) {
  const { styles } = useThemeStyles(createStyles);
  const { theme } = useTheme();
  const insets = useSafeAreaInsets();
  useSyncScheduler(token);
  return (
    <View style={styles.tabShell}>
    <Tab.Navigator
      initialRouteName="Gallery"
      screenOptions={{
        headerShown: false,
        tabBarActiveTintColor: theme.colors.primary,
        tabBarInactiveTintColor: theme.colors.textMuted,
        tabBarHideOnKeyboard: true,
        tabBarLabelStyle: {
          fontSize: 11,
          fontWeight: "700"
        },
        tabBarStyle: {
          backgroundColor: theme.colors.card,
          borderTopColor: theme.colors.border,
          height: 64 + insets.bottom,
          paddingBottom: insets.bottom,
          paddingTop: 6
        }
      }}
    >
      <Tab.Screen
        name="Dashboard"
        options={{
          tabBarIcon: ({ color, focused }) => <TabIcon color={color} focused={focused} name="home" />
        }}
      >
        {() => (
          <ScreenShell>
            <DashboardScreen user={user} token={token} onLogout={onLogout} />
          </ScreenShell>
        )}
      </Tab.Screen>
      <Tab.Screen
        name="Gallery"
        options={{
          tabBarIcon: ({ color, focused }) => <TabIcon color={color} focused={focused} name="images" />
        }}
      >
        {() => (
          <ScreenShell>
            <GalleryScreen
              setTileScale={setTileScale}
              tileMode={tileMode}
              tileScale={tileScale}
              token={token}
              user={user}
            />
          </ScreenShell>
        )}
      </Tab.Screen>
      <Tab.Screen
        name="Documents"
        options={{
          tabBarIcon: ({ color, focused }) => (
            <TabIcon color={color} focused={focused} name="document-text" />
          )
        }}
      >
        {() => (
          <ScreenShell>
            <DocumentsScreen user={user} token={token} />
          </ScreenShell>
        )}
      </Tab.Screen>
      <Tab.Screen
        name="Music"
        options={{
          tabBarIcon: ({ color, focused }) => (
            <TabIcon color={color} focused={focused} name="musical-notes" />
          )
        }}
      >
        {() => (
          <ScreenShell>
            <MusicScreen user={user} token={token} />
          </ScreenShell>
        )}
      </Tab.Screen>
      <Tab.Screen
        name="Settings"
        options={{
          tabBarIcon: ({ color, focused }) => <TabIcon color={color} focused={focused} name="settings" />
        }}
      >
        {() => (
          <ScreenShell>
            <SettingsScreen
              setTileMode={setTileMode}
              tileMode={tileMode}
              token={token}
              user={user}
            />
          </ScreenShell>
        )}
      </Tab.Screen>
      {user.isAdmin ? (
        <Tab.Screen
          name="Admin"
        options={{
          tabBarIcon: ({ color, focused }) => (
            <TabIcon color={color} focused={focused} name="shield-checkmark" />
          )
        }}
        >
          {() => (
            <ScreenShell>
              <AdminScreen token={token} currentUser={user} />
            </ScreenShell>
          )}
        </Tab.Screen>
      ) : null}
    </Tab.Navigator>
    <MiniPlayerBar />
    </View>
  );
}

type LocalPhoto = {
  assetId: string;
  uri: string;
  displayUri?: string;
  fileName: string;
  mimeType: string;
};

type GalleryFilter = "all" | "photos" | "videos" | "favorites" | "backedup" | "pending";

const GALLERY_FILTERS: {
  key: GalleryFilter;
  label: string;
  icon?: React.ComponentProps<typeof Ionicons>["name"];
}[] = [
  { key: "all", label: "All media" },
  { key: "photos", label: "Photos", icon: "image" },
  { key: "videos", label: "Videos", icon: "videocam" },
  { key: "favorites", label: "Favorites", icon: "star" }
];

type TileMode = "normal" | "random";

// Tile sizing is driven by two settings: a Normal/Random mode toggle (in
// Settings) and a continuous scale changed by pinching the gallery grid.
const MIN_TILE_SCALE = 0.4;
const MAX_TILE_SCALE = 1.6;

// tileSeed hashes an id so the "random" tile layout stays stable across
// re-renders (each tile keeps its size instead of shuffling on refresh).
function tileSeed(value: string | number) {
  const str = String(value);
  let hash = 0;
  for (let i = 0; i < str.length; i++) {
    hash = (hash * 31 + str.charCodeAt(i)) | 0;
  }
  return hash >>> 0;
}

// scaleToTileWidth converts a pinch scale to a cell width percentage:
// 0.4 → four per row, 0.6 → three per row, 1.0 → two per row, 1.6 → one per row.
function scaleToTileWidth(scale: number): number {
  if (scale <= 0.6) {
    // 0.4 → 24%, 0.6 → 31.5% (four per row down to three per row).
    return 24 + ((scale - MIN_TILE_SCALE) / (0.6 - MIN_TILE_SCALE)) * (31.5 - 24);
  }
  if (scale <= 1) {
    // 0.6 → 31.5%, 1.0 → 48% (three per row down to two per row).
    return 31.5 + ((scale - 0.6) / (1 - 0.6)) * (48 - 31.5);
  }
  // 1.0 → 48%, 1.6 → 100% (two per row up to a single column).
  return 48 + ((scale - 1) / (MAX_TILE_SCALE - 1)) * 52;
}

// tileLayoutFor maps the tile mode + pinch scale to a cell width and aspect
// ratio. Random mode mixes full-width, half-width and third-width tiles with
// varied heights so some photos render long/big and others small; Normal mode
// keeps a uniform grid whose size follows the pinch scale.
function tileLayoutFor(
  mode: TileMode,
  scale: number,
  seed: string | number,
  index: number
): { width: DimensionValue; aspectRatio: number } {
  if (mode === "random") {
    const patterns: { width: number; aspectRatio: number }[] = [
      { width: 100, aspectRatio: 0.8 }, // long / big
      { width: 48, aspectRatio: 1.15 },
      { width: 31.5, aspectRatio: 1.35 },
      { width: 48, aspectRatio: 0.9 },
      { width: 31.5, aspectRatio: 1 },
      { width: 100, aspectRatio: 1.0 },
      { width: 48, aspectRatio: 1.25 },
      { width: 31.5, aspectRatio: 0.85 }
    ];
    const pattern = patterns[tileSeed(seed) % patterns.length];
    const scaled = Math.min(100, Math.max(20, pattern.width * scale));
    return { width: `${scaled}%`, aspectRatio: pattern.aspectRatio };
  }
  return { width: `${scaleToTileWidth(scale)}%`, aspectRatio: 1 };
}

// readableLocalUri resolves a media-library asset to a URI the app can actually
// open and display. getAssetsAsync returns ph:// (iOS) or file:// MediaStore
// paths (Android) which Image cannot always read; getAssetInfoAsync's localUri
// is the app-readable copy. Falls back to the asset's own uri on failure.
async function readableLocalUri(assetId: string, fallback: string) {
  try {
    const info = await MediaLibrary.getAssetInfoAsync(assetId);
    if (info.localUri) {
      return info.localUri;
    }
  } catch {
    // Fall back to the asset's own uri.
  }
  return fallback;
}

const MAX_LOCAL_PHOTOS = 500;

function mimeTypeForFile(name: string) {
  const lower = name.toLowerCase();
  if (lower.endsWith(".png")) {
    return "image/png";
  }
  if (lower.endsWith(".gif")) {
    return "image/gif";
  }
  if (lower.endsWith(".webp")) {
    return "image/webp";
  }
  if (lower.endsWith(".heic") || lower.endsWith(".heif")) {
    return "image/heic";
  }
  return "image/jpeg";
}

// uploadableUri resolves a media-library asset to a URI the upload call can
// stream (ph:// or content:// URIs cannot be sent via FormData).
async function uploadableUri(photo: LocalPhoto) {
  if (photo.displayUri) {
    return photo.displayUri;
  }
  if (!photo.assetId) {
    return photo.uri;
  }
  return readableLocalUri(photo.assetId, photo.uri);
}

// collectLocalPhotos scans the device's media library for photos the app can
// display and upload. Used by the gallery screen and the sync scheduler.
async function collectLocalPhotos(): Promise<LocalPhoto[]> {
  if (Platform.OS === "web") {
    return [];
  }
  const permission = await MediaLibrary.requestPermissionsAsync(false, ["photo"]);
  if (!permission.granted) {
    return [];
  }
  const assets: MediaLibrary.Asset[] = [];
  let after: string | undefined;
  let hasNextPage = true;
  while (hasNextPage && assets.length < MAX_LOCAL_PHOTOS) {
    const page = await MediaLibrary.getAssetsAsync({
      first: 100,
      after,
      mediaType: ["photo"],
      sortBy: [["creationTime", false]]
    });
    assets.push(...page.assets);
    hasNextPage = page.hasNextPage;
    after = page.endCursor;
  }
  return Promise.all(
    assets.map(async (asset) => ({
      assetId: asset.id,
      uri: asset.uri,
      displayUri: await readableLocalUri(asset.id, asset.uri),
      fileName: asset.filename,
      mimeType: mimeTypeForFile(asset.filename)
    }))
  );
}

// isImage distinguishes photos from every other backed-up file type, so the
// gallery never shows documents or audio as image tiles.
function isImage(file: BackedUpFile) {
  return file.contentType.startsWith("image/");
}

// isVideo distinguishes videos, which the gallery can play back in the
// viewer but cannot thumbnail with the image pipeline.
function isVideo(file: BackedUpFile) {
  return file.contentType.startsWith("video/");
}

// isDocument keeps the Documents section strictly document-focused: images,
// videos and audio belong to Gallery and Music only.
function isDocument(file: BackedUpFile) {
  return (
    !file.contentType.startsWith("image/") &&
    !file.contentType.startsWith("video/") &&
    !file.contentType.startsWith("audio/")
  );
}

type DocFilter = "all" | "recent" | "favorites" | "backedup" | "pending";

const DOC_FILTERS: { key: DocFilter; label: string }[] = [
  { key: "all", label: "All" },
  { key: "recent", label: "Recent" },
  { key: "favorites", label: "Favorites" },
  { key: "backedup", label: "Backed up" },
  { key: "pending", label: "Pending" }
];

// documentKind buckets a file by extension so each row gets a recognizable
// type icon + label (PDF, Spreadsheet, Slides, …) instead of a generic file.
function documentKind(file: BackedUpFile): {
  label: string;
  icon: React.ComponentProps<typeof Ionicons>["name"];
} {
  const ext = file.name.toLowerCase().split(".").pop() ?? "";
  if (["pdf"].includes(ext)) {
    return { label: "PDF", icon: "document-text" };
  }
  if (["xls", "xlsx", "csv", "ods"].includes(ext)) {
    return { label: "Spreadsheet", icon: "grid" };
  }
  if (["ppt", "pptx", "odp"].includes(ext)) {
    return { label: "Slides", icon: "easel" };
  }
  if (["doc", "docx", "odt", "rtf"].includes(ext)) {
    return { label: "Document", icon: "document" };
  }
  if (["txt", "md", "markdown"].includes(ext)) {
    return { label: "Text", icon: "document-text-outline" };
  }
  if (["zip", "rar", "7z", "tar", "gz"].includes(ext)) {
    return { label: "Archive", icon: "archive" };
  }
  return { label: "File", icon: "document" };
}

function GalleryScreen({
  setTileScale,
  tileMode,
  tileScale,
  token,
  user
}: {
  setTileScale: (scale: number) => void;
  tileMode: TileMode;
  tileScale: number;
  token: string;
  user: AuthUser;
}) {
  const { styles, theme } = useThemeStyles(createStyles);
  const [serverFiles, setServerFiles] = useState<BackedUpFile[]>([]);
  const [localPhotos, setLocalPhotos] = useState<LocalPhoto[]>([]);
  const [uploadedLocalUris, setUploadedLocalUris] = useState<Set<string>>(new Set());

  // Restore the set of photos already backed up so a restart never re-uploads
  // photos that are already on the server.
  useEffect(() => {
    loadUploadedUris().then((uris) => setUploadedLocalUris(new Set(uris)));
  }, []);

  async function recordUpload(uri: string) {
    setUploadedLocalUris((prev) => new Set(prev).add(uri));
    await markUploaded(uri);
  }
  const [loading, setLoading] = useState(true);
  const [picking, setPicking] = useState(false);
  const [uploadingUri, setUploadingUri] = useState<string | null>(null);
  const [uploadProgress, setUploadProgress] = useState<{
    done: number;
    total: number;
    currentBytes: number;
  } | null>(null);
  const [lastUpload, setLastUpload] = useState<{ name: string; size: number } | null>(null);
  const [deletingId, setDeletingId] = useState<number | null>(null);
  const [viewingIndex, setViewingIndex] = useState<number | null>(null);
  const [viewingAlbumId, setViewingAlbumId] = useState<number | null>(null);
  const [searchQuery, setSearchQuery] = useState("");
  const [filter, setFilter] = useState<GalleryFilter>("all");

  // pinchResponder turns a two-finger pinch on the grid into a gradual tile
  // resize: spreading fingers grows tiles, pinching shrinks them. It only
  // claims the gesture when two fingers are down so single-finger scroll and
  // tap still work normally.
  const pinchStart = useRef<{ distance: number; scale: number } | null>(null);
  const pinchResponder = useMemo(
    () =>
      PanResponder.create({
        onMoveShouldSetPanResponder: (_, gesture) => gesture.numberActiveTouches === 2,
        onPanResponderGrant: (event) => {
          const touches = event.nativeEvent.touches;
          if (touches.length < 2) {
            return;
          }
          pinchStart.current = {
            distance: Math.hypot(
              touches[0].pageX - touches[1].pageX,
              touches[0].pageY - touches[1].pageY
            ),
            scale: pinchScaleRef.current
          };
        },
        onPanResponderMove: (event) => {
          const start = pinchStart.current;
          const touches = event.nativeEvent.touches;
          if (!start || touches.length < 2) {
            return;
          }
          const distance = Math.hypot(
            touches[0].pageX - touches[1].pageX,
            touches[0].pageY - touches[1].pageY
          );
          if (start.distance > 0) {
            setTileScale(start.scale * (distance / start.distance));
          }
        },
        onPanResponderRelease: () => {
          pinchStart.current = null;
        },
        onPanResponderTerminate: () => {
          pinchStart.current = null;
        }
      }),
    // tileScale is read from a ref-compatible closure value: the responder is
    // created once and always starts from the latest scale via the ref below.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    []
  );
  // Keep the pinch baseline in sync with the current scale without recreating
  // the responder on every render.
  const pinchScaleRef = useRef(tileScale);
  pinchScaleRef.current = tileScale;

  const [selecting, setSelecting] = useState(false);
  const [selectedServer, setSelectedServer] = useState<Set<number>>(new Set());
  const [selectedLocal, setSelectedLocal] = useState<Set<string>>(new Set());
  const [fabSheetOpen, setFabSheetOpen] = useState(false);
  const [syncingNow, setSyncingNow] = useState(false);
  const [protection, setProtection] = useState<ProtectionSummary | null>(null);
  const [protectionLoading, setProtectionLoading] = useState(true);

  // Collections (albums) state: the album list, the open album detail, the
  // create/rename modal, and the add-photos picker.
  const [albums, setAlbums] = useState<Album[]>([]);
  const [openAlbum, setOpenAlbum] = useState<AlbumDetail | null>(null);
  const [albumModal, setAlbumModal] = useState<
    { mode: "create" } | { mode: "rename"; album: Album } | null
  >(null);
  const [albumName, setAlbumName] = useState("");
  const [albumBusy, setAlbumBusy] = useState(false);
  const [addPhotosOpen, setAddPhotosOpen] = useState(false);
  const [pickerSelected, setPickerSelected] = useState<Set<number>>(new Set());

  // The two side-swappable cards: Photos and Collections.
  const [cardIndex, setCardIndex] = useState(0);
  const cardsRef = useRef<ScrollView>(null);
  const { width } = useWindowDimensions();

  // Briefly show a verified-bytes confirmation after an upload completes, so it
  // is clear the photo really reached the server instead of just "disappearing".
  useEffect(() => {
    if (!lastUpload) {
      return;
    }
    const timer = setTimeout(() => setLastUpload(null), 5000);
    return () => clearTimeout(timer);
  }, [lastUpload]);

  async function refresh() {
    const [filesResponse, albumsResponse, protectionResult] = await Promise.all([
      listFiles(token),
      listAlbums(token),
      getProtection(token)
    ]);
    setServerFiles(filesResponse.files ?? []);
    setAlbums(albumsResponse.albums ?? []);
    setProtection(protectionResult.protection);
  }

  async function loadLocalPhotos() {
    setLocalPhotos(await collectLocalPhotos());
  }

  useEffect(() => {
    Promise.all([refresh(), loadLocalPhotos()])
      .catch((error) =>
        Alert.alert("Could not load gallery", error instanceof Error ? error.message : "Try again.")
      )
      .finally(() => {
        setLoading(false);
        setProtectionLoading(false);
      });
  }, [token]);

  // uploadAssets uploads a batch of picked/captured media, reporting progress
  // and a verified-bytes confirmation when every file has landed on the server.
  async function uploadAssets(assets: ImagePicker.ImagePickerAsset[]) {
    if (assets.length === 0) {
      return;
    }
    setUploadProgress({ done: 0, total: assets.length, currentBytes: 0 });
    let failed = 0;
    let lastVerified: { name: string; size: number } | null = null;
    for (const photo of assets) {
      setUploadProgress((prev) =>
        prev ? { ...prev, currentBytes: photo.fileSize ?? 0 } : prev
      );
      try {
        const created = await uploadFile(
          token,
          {
            uri: photo.uri,
            name: photo.fileName ?? `photo-${Date.now()}-${photo.uri.slice(-8)}.jpg`,
            mimeType: photo.mimeType ?? "image/jpeg",
            file: photo.file
          },
          photo.fileSize
        );
        // The server reports the exact byte count it stored, so the
        // confirmation proves the photo data really transferred.
        lastVerified = { name: created.file.name, size: created.file.size };
        await recordUpload(photo.uri);
      } catch {
        failed += 1;
      }
      setUploadProgress((prev) => (prev ? { ...prev, done: prev.done + 1 } : prev));
    }
    setUploadProgress(null);
    if (lastVerified) {
      setLastUpload(lastVerified);
    }
    await refresh();
    if (failed > 0) {
      Alert.alert(
        "Some uploads failed",
        `${failed} of ${assets.length} selected photos could not be uploaded.`
      );
    }
  }

  async function addPhotos() {
    setPicking(true);
    try {
      const permission = await ImagePicker.requestMediaLibraryPermissionsAsync();
      if (!permission.granted) {
        Alert.alert(
          "Photo access denied",
          "Allow photo library access to pick images from this device."
        );
        return;
      }
      const result = await ImagePicker.launchImageLibraryAsync({
        mediaTypes: ["images", "videos"],
        allowsMultipleSelection: true,
        quality: 1
      });
      if (!result.canceled && result.assets.length > 0) {
        await uploadAssets(result.assets);
      }
    } catch (error) {
      Alert.alert(
        "Could not open photo library",
        error instanceof Error ? error.message : "Try again."
      );
    } finally {
      setPicking(false);
    }
  }

  async function takePhoto() {
    const permission = await ImagePicker.requestCameraPermissionsAsync();
    if (!permission.granted) {
      Alert.alert("Camera access denied", "Allow camera access to take photos for backup.");
      return;
    }
    const result = await ImagePicker.launchCameraAsync({
      mediaTypes: ["images"],
      quality: 1
    });
    if (!result.canceled && result.assets.length > 0) {
      await uploadAssets(result.assets);
    }
  }

  async function recordVideo() {
    const permission = await ImagePicker.requestCameraPermissionsAsync();
    if (!permission.granted) {
      Alert.alert("Camera access denied", "Allow camera access to record videos for backup.");
      return;
    }
    const result = await ImagePicker.launchCameraAsync({
      mediaTypes: ["videos"],
      quality: 1
    });
    if (!result.canceled && result.assets.length > 0) {
      await uploadAssets(result.assets);
    }
  }

  async function uploadLocalPhoto(photo: LocalPhoto) {
    setUploadingUri(photo.uri);
    try {
      // Media library asset URIs are ph:// (iOS) or content:// (Android) and
      // cannot be streamed by FormData — resolve a file:// copy first.
      const uri = await uploadableUri(photo);
      await uploadFile(token, {
        uri,
        name: photo.fileName,
        mimeType: photo.mimeType
      });
      await recordUpload(photo.uri);
      await refresh();
    } catch (error) {
      Alert.alert("Upload failed", error instanceof Error ? error.message : "Try again.");
    } finally {
      setUploadingUri(null);
    }
  }

  function confirmDelete(file: BackedUpFile) {
    Alert.alert("Delete photo", `Remove "${file.name}" from the server?`, [
      { text: "Cancel", style: "cancel" },
      { text: "Delete", style: "destructive", onPress: () => removeFile(file) }
    ]);
  }

  async function removeFile(file: BackedUpFile) {
    setDeletingId(file.id);
    try {
      await deleteFile(token, file.id);
      await refresh();
      // A deleted photo also leaves every album that contained it.
      if (openAlbum) {
        setOpenAlbum(await getAlbum(token, openAlbum.album.id));
      }
    } catch (error) {
      Alert.alert("Could not delete photo", error instanceof Error ? error.message : "Try again.");
    } finally {
      setDeletingId(null);
    }
  }

  async function toggleFavorite(file: BackedUpFile) {
    try {
      const result = await setFavorite(token, file.id, !file.favorite);
      setServerFiles((prev) => prev.map((f) => (f.id === file.id ? result.file : f)));
      if (openAlbum) {
        setOpenAlbum((prev) =>
          prev
            ? {
                ...prev,
                photos: prev.photos.map((p) => (p.id === file.id ? { ...p, favorite: result.file.favorite } : p))
              }
            : prev
        );
      }
    } catch (error) {
      Alert.alert(
        "Could not update favorite",
        error instanceof Error ? error.message : "Try again."
      );
    }
  }

  // --- Selection mode ------------------------------------------------

  function toggleServerSelected(id: number) {
    setSelectedServer((prev) => {
      const next = new Set(prev);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
  }

  function toggleLocalSelected(uri: string) {
    setSelectedLocal((prev) => {
      const next = new Set(prev);
      if (next.has(uri)) {
        next.delete(uri);
      } else {
        next.add(uri);
      }
      return next;
    });
  }

  function exitSelection() {
    setSelecting(false);
    setSelectedServer(new Set());
    setSelectedLocal(new Set());
  }

  function selectAllVisible() {
    const serverIds = visibleServerPhotos.map((file) => file.id);
    const localUris = visibleLocalPhotos.map((photo) => photo.uri);
    const allSelected =
      serverIds.length > 0 &&
      serverIds.every((id) => selectedServer.has(id)) &&
      (localUris.length === 0 || localUris.every((uri) => selectedLocal.has(uri)));
    if (allSelected) {
      setSelectedServer(new Set());
      setSelectedLocal(new Set());
    } else {
      setSelectedServer(new Set(serverIds));
      setSelectedLocal(new Set(localUris));
    }
  }

  async function favoriteSelected() {
    try {
      for (const id of selectedServer) {
        await setFavorite(token, id, true);
      }
      await refresh();
      exitSelection();
    } catch (error) {
      Alert.alert(
        "Could not update favorites",
        error instanceof Error ? error.message : "Try again."
      );
    }
  }

  function deleteSelected() {
    const count = selectionCount;
    if (count === 0) {
      return;
    }
    Alert.alert(
      "Delete photos",
      `Remove ${count} ${count === 1 ? "photo" : "photos"}? Server copies will be deleted.`,
      [
        { text: "Cancel", style: "cancel" },
        {
          text: "Delete",
          style: "destructive",
          onPress: async () => {
            try {
              for (const id of selectedServer) {
                await deleteFile(token, id);
              }
              if (selectedLocal.size > 0 && Platform.OS !== "web") {
                const assetIds = [...selectedLocal]
                  .map((uri) => localPhotos.find((photo) => photo.uri === uri)?.assetId)
                  .filter((id): id is string => Boolean(id));
                if (assetIds.length > 0) {
                  await MediaLibrary.deleteAssetsAsync(assetIds);
                }
              }
              await Promise.all([refresh(), loadLocalPhotos()]);
              exitSelection();
            } catch (error) {
              Alert.alert(
                "Could not delete photos",
                error instanceof Error ? error.message : "Try again."
              );
            }
          }
        }
      ]
    );
  }

  function addSelectedToAlbum() {
    if (selectedServer.size === 0) {
      return;
    }
    if (albums.length === 0) {
      Alert.alert("No albums", "Create an album first, then add photos to it.");
      return;
    }
    Alert.alert(
      "Add to album",
      `Add ${selectedServer.size} ${selectedServer.size === 1 ? "photo" : "photos"} to:`,
      [
        ...albums.map((album) => ({
          text: album.name,
          onPress: async () => {
            try {
              for (const id of selectedServer) {
                await addAlbumPhoto(token, album.id, id);
              }
              await refresh();
              exitSelection();
            } catch (error) {
              Alert.alert(
                "Could not add to album",
                error instanceof Error ? error.message : "Try again."
              );
            }
          }
        })),
        { text: "Cancel", style: "cancel" }
      ]
    );
  }

  // backupPendingNow uploads every local photo that is not yet backed up, so
  // the gallery banner's "Backup now" clears the pending queue in one tap.
  async function backupPendingNow() {
    setSyncingNow(true);
    try {
      await runSyncWindow(token, 60_000);
      await Promise.all([refresh(), loadLocalPhotos()]);
    } catch (error) {
      Alert.alert("Backup failed", error instanceof Error ? error.message : "Try again.");
    } finally {
      setSyncingNow(false);
    }
  }

  // --- Collections (albums) -------------------------------------------

  function goToCard(index: number) {
    setCardIndex(index);
    cardsRef.current?.scrollTo({ x: width * index, y: 0, animated: true });
  }

  function albumCoverSource(album: Album) {
    if (album.coverFileId === 0) {
      return null;
    }
    return serverThumbSource({ id: album.coverFileId } as BackedUpFile);
  }

  async function openAlbumDetail(album: Album) {
    try {
      const detail = await getAlbum(token, album.id);
      setOpenAlbum(detail);
    } catch (error) {
      Alert.alert("Could not open album", error instanceof Error ? error.message : "Try again.");
    }
  }

  function openCreateAlbum() {
    setAlbumName("");
    setAlbumModal({ mode: "create" });
  }

  function openRenameAlbum(album: Album) {
    setAlbumName(album.name);
    setAlbumModal({ mode: "rename", album });
  }

  async function saveAlbum() {
    const modal = albumModal;
    if (!modal) {
      return;
    }
    const name = albumName.trim();
    if (name === "") {
      Alert.alert("Name required", "Give the album a name.");
      return;
    }
    setAlbumBusy(true);
    try {
      if (modal.mode === "create") {
        const created = await createAlbum(token, name);
        await refresh();
        // Open the new album straight away so photos can be added.
        setAlbumModal(null);
        await openAlbumDetail(created.album);
      } else {
        await renameAlbum(token, modal.album.id, name);
        await refresh();
        if (openAlbum && openAlbum.album.id === modal.album.id) {
          setOpenAlbum({ ...openAlbum, album: { ...openAlbum.album, name } });
        }
        setAlbumModal(null);
      }
    } catch (error) {
      Alert.alert("Could not save album", error instanceof Error ? error.message : "Try again.");
    } finally {
      setAlbumBusy(false);
    }
  }

  function confirmDeleteAlbum(album: Album) {
    Alert.alert("Delete album", `Delete "${album.name}"? Its photos stay in the gallery.`, [
      { text: "Cancel", style: "cancel" },
      { text: "Delete", style: "destructive", onPress: () => removeAlbum(album) }
    ]);
  }

  async function removeAlbum(album: Album) {
    try {
      await deleteAlbum(token, album.id);
      if (openAlbum?.album.id === album.id) {
        setOpenAlbum(null);
      }
      await refresh();
    } catch (error) {
      Alert.alert("Could not delete album", error instanceof Error ? error.message : "Try again.");
    }
  }

  function openAddPhotos() {
    setPickerSelected(new Set());
    setAddPhotosOpen(true);
  }

  function togglePickerPhoto(fileId: number) {
    setPickerSelected((prev) => {
      const next = new Set(prev);
      if (next.has(fileId)) {
        next.delete(fileId);
      } else {
        next.add(fileId);
      }
      return next;
    });
  }

  async function confirmAddPhotos() {
    if (!openAlbum || pickerSelected.size === 0) {
      return;
    }
    setAlbumBusy(true);
    try {
      for (const fileId of pickerSelected) {
        await addAlbumPhoto(token, openAlbum.album.id, fileId);
      }
      setAddPhotosOpen(false);
      setOpenAlbum(await getAlbum(token, openAlbum.album.id));
      await refresh();
    } catch (error) {
      Alert.alert("Could not add photos", error instanceof Error ? error.message : "Try again.");
    } finally {
      setAlbumBusy(false);
    }
  }

  async function removePhotoFromAlbum(photo: AlbumPhoto) {
    if (!openAlbum) {
      return;
    }
    try {
      setOpenAlbum(await removeAlbumPhoto(token, openAlbum.album.id, photo.id));
      await refresh();
    } catch (error) {
      Alert.alert("Could not remove photo", error instanceof Error ? error.message : "Try again.");
    }
  }

  function openAlbumPhoto(photo: AlbumPhoto) {
    const index = openAlbum?.photos.findIndex((p) => p.id === photo.id) ?? -1;
    if (index >= 0) {
      setViewingAlbumId(openAlbum?.album.id ?? null);
      setViewingIndex(index);
    }
  }

  // Auth for <Image> is carried in the URL (?token=) on every platform: the
  // native image loader cannot always attach custom Authorization headers, but
  // the backend accepts the token query parameter for content and thumbnails.
  function serverThumbSource(file: BackedUpFile) {
    const uri = fileThumbnailUrl(file.id);
    return { uri: `${uri}?token=${encodeURIComponent(token)}` };
  }

  function openServerPhoto(file: BackedUpFile) {
    const index = visibleServerPhotos.indexOf(file);
    if (index >= 0) {
      setViewingIndex(index);
    }
  }

  function openLocalPhoto(photo: LocalPhoto) {
    const index = visibleLocalPhotos.indexOf(photo);
    if (index >= 0) {
      setViewingIndex(visibleServerPhotos.length + index);
    }
  }

  function confirmDeleteFromViewer() {
    const photo = viewingPhoto;
    if (!photo || photo.kind !== "server") {
      return;
    }
    Alert.alert("Delete photo", `Remove "${photo.file.name}" from the server?`, [
      { text: "Cancel", style: "cancel" },
      {
        text: "Delete",
        style: "destructive",
        onPress: () => {
          setViewingIndex(null);
          removeFile(photo.file);
        }
      }
    ]);
  }

  const totalBytes = serverFiles.reduce((sum, file) => sum + file.size, 0);
  const quotaBytes = user.storageQuotaMB > 0 ? user.storageQuotaMB * 1024 * 1024 : 0;
  const usedFraction = quotaBytes > 0 ? Math.min(totalBytes / quotaBytes, 1) : 0;
  const percentUsed = Math.round(usedFraction * 100);
  const nearFull = quotaBytes > 0 && usedFraction >= 0.9;

  // Photos and videos belong in the grid and viewer; the full file list above
  // still feeds the storage-used bar. Search + the Favorites filter narrow
  // what is shown and what the viewer navigates through.
  const serverMedia = serverFiles.filter((file) => isImage(file) || isVideo(file));
  const serverPhotos = serverMedia;
  const localPending = localPhotos.filter((photo) => !uploadedLocalUris.has(photo.uri));
  const query = searchQuery.trim().toLowerCase();
  const matchesType = (file: BackedUpFile) => {
    if (filter === "photos" && !isImage(file)) {
      return false;
    }
    if (filter === "videos" && !isVideo(file)) {
      return false;
    }
    if (filter === "favorites" && !file.favorite) {
      return false;
    }
    // Server files are all backed up, so the Pending filter never matches them.
    if (filter === "pending") {
      return false;
    }
    return true;
  };
  const matchesPhoto = (file: BackedUpFile) =>
    (query === "" || `${file.name} ${file.title ?? ""}`.toLowerCase().includes(query)) &&
    matchesType(file);
  const visibleServerPhotos = serverPhotos.filter(matchesPhoto);
  const showLocal =
    filter === "all" || filter === "photos" || filter === "videos" || filter === "pending";
  const visibleLocalPhotos = showLocal
    ? localPending.filter((photo) => query === "" || photo.fileName.toLowerCase().includes(query))
    : [];
  const totalPhotos = visibleServerPhotos.length + visibleLocalPhotos.length;
  const selectionCount = selectedServer.size + selectedLocal.size;

  // Timeline: server photos grouped into Today / Yesterday / Earlier so the
  // gallery reads like a photo app rather than a file list.
  const todayKey = new Date().toDateString();
  const yesterdayKey = new Date(Date.now() - 86_400_000).toDateString();
  const timeline: { title: string; files: BackedUpFile[] }[] = [
    { title: "Today", files: [] },
    { title: "Yesterday", files: [] },
    { title: "Earlier", files: [] }
  ];
  const timelineIndex: Record<string, number> = { [todayKey]: 0, [yesterdayKey]: 1 };
  for (const file of visibleServerPhotos) {
    const key = new Date(file.createdAt).toDateString();
    timeline[timelineIndex[key] ?? 2].files.push(file);
  }

  const bannerPending = localPending.length > 0;
  const bannerOk = !bannerPending && protection !== null && protection.status === "protected";

  // The viewer navigates through whatever list launched it: the filtered
  // Photos grid, or the photos of the open album.
  const albumViewerPhotos: ViewerPhoto[] =
    viewingAlbumId !== null && openAlbum
      ? openAlbum.photos.map((photo) => ({ kind: "server" as const, file: photo }))
      : [];
  const viewerPhotos: ViewerPhoto[] =
    albumViewerPhotos.length > 0
      ? albumViewerPhotos
      : [
          ...visibleServerPhotos.map((file) => ({ kind: "server" as const, file })),
          ...visibleLocalPhotos.map((photo) => ({ kind: "local" as const, photo }))
        ];
  const viewingPhoto =
    viewingIndex !== null ? viewerPhotos[viewingIndex] : undefined;

  return (
    <View style={styles.galleryRoot}>
      <View style={styles.galleryHeader}>
        {selecting ? (
          <>
            <Pressable
              accessibilityLabel="Exit selection"
              accessibilityRole="button"
              onPress={exitSelection}
              style={({ pressed }) => [styles.backButton, pressed && styles.pressed]}
            >
              <Ionicons name="close" color={theme.colors.primary} size={20} />
            </Pressable>
            <Text style={styles.selectionTitle}>{selectionCount} selected</Text>
            <View style={styles.headerActions}>
              <Pressable
                accessibilityLabel="Select all"
                accessibilityRole="button"
                onPress={selectAllVisible}
                style={({ pressed }) => [styles.selectionIcon, pressed && styles.pressed]}
              >
                <Ionicons
                  name="checkmark-done-circle-outline"
                  color={theme.colors.primary}
                  size={20}
                />
              </Pressable>
              <Pressable
                accessibilityLabel="Favorite selected"
                accessibilityRole="button"
                disabled={selectedServer.size === 0}
                onPress={favoriteSelected}
                style={({ pressed }) => [styles.selectionIcon, pressed && styles.pressed]}
              >
                <Ionicons
                  name="star"
                  color={
                    selectedServer.size === 0 ? theme.colors.textFaint : theme.colors.warning
                  }
                  size={20}
                />
              </Pressable>
              <Pressable
                accessibilityLabel="Add selected to album"
                accessibilityRole="button"
                disabled={selectedServer.size === 0 || albums.length === 0}
                onPress={addSelectedToAlbum}
                style={({ pressed }) => [styles.selectionIcon, pressed && styles.pressed]}
              >
                <Ionicons
                  name="albums"
                  color={
                    selectedServer.size === 0 || albums.length === 0
                      ? theme.colors.textFaint
                      : theme.colors.primary
                  }
                  size={20}
                />
              </Pressable>
              <Pressable
                accessibilityLabel="Delete selected"
                accessibilityRole="button"
                disabled={selectionCount === 0}
                onPress={deleteSelected}
                style={({ pressed }) => [styles.selectionIcon, pressed && styles.pressed]}
              >
                <Ionicons
                  name="trash"
                  color={selectionCount === 0 ? theme.colors.textFaint : theme.colors.danger}
                  size={20}
                />
              </Pressable>
            </View>
          </>
        ) : (
          <View style={styles.galleryHeaderColumn}>
            <Text style={styles.adminTitle}>Gallery</Text>
            <View style={styles.galleryTabRow}>
              <View style={styles.galleryTabSide}>
                <Text style={styles.galleryCount}>
                  {serverMedia.length} {serverMedia.length === 1 ? "media" : "media"} ·{" "}
                  {formatBytes(totalBytes)}
                </Text>
              </View>
              <View style={styles.galleryTabs}>
                {["Photos", "Albums"].map((label, index) => (
                  <Pressable
                    key={label}
                    onPress={() => goToCard(index)}
                    style={[styles.galleryTab, cardIndex === index && styles.galleryTabActive]}
                  >
                    <Text
                      style={[
                        styles.galleryTabText,
                        cardIndex === index && styles.galleryTabTextActive
                      ]}
                    >
                      {label}
                    </Text>
                  </Pressable>
                ))}
              </View>
              <View style={[styles.galleryTabSide, styles.galleryTabSideRight]}>
                {!protectionLoading && protection ? (
                  <Pressable
                    accessibilityLabel={
                      bannerOk
                        ? "Everything backed up"
                        : bannerPending
                          ? "Back up pending photos"
                          : "Some files need attention"
                    }
                    accessibilityRole="button"
                    disabled={syncingNow || bannerOk}
                    onPress={backupPendingNow}
                    style={({ pressed }) => [styles.backupStatusBadge, pressed && styles.pressed]}
                  >
                    <Ionicons
                      color={
                        bannerOk ? theme.colors.success : bannerPending ? theme.colors.warning : theme.colors.danger
                      }
                      name={
                        bannerOk
                          ? "checkmark-circle"
                          : bannerPending
                            ? "cloud-upload"
                            : "alert-circle"
                      }
                      size={20}
                    />
                    {bannerPending ? (
                      <Text style={styles.backupStatusCount}>{localPending.length}</Text>
                    ) : null}
                  </Pressable>
                ) : null}
              </View>
            </View>
          </View>
        )}
      </View>

      <ScrollView
        ref={cardsRef}
        decelerationRate="fast"
        horizontal
        onMomentumScrollEnd={(event) => {
          const page = Math.round(event.nativeEvent.contentOffset.x / width);
          setCardIndex(clamp(page, 0, 1));
        }}
        pagingEnabled
        showsHorizontalScrollIndicator={false}
        style={styles.galleryScroll}
      >
        {/* Photos card: storage, search, and the photo grid. */}
        <View style={{ width }}>
          <ScrollView
            contentContainerStyle={styles.galleryContent}
            refreshControl={
              <RefreshControl
                onRefresh={async () => {
                  try {
                    await Promise.all([refresh(), loadLocalPhotos()]);
                  } catch (error) {
                    Alert.alert("Refresh failed", error instanceof Error ? error.message : "Try again.");
                  }
                }}
                refreshing={loading}
                tintColor={theme.colors.primary}
              />
            }
          >
            {(uploadingUri !== null || uploadProgress !== null || lastUpload !== null) ? (
              <View style={styles.uploadStrip}>
                <Text style={styles.uploadStripText}>
                  {uploadingUri !== null
                    ? "Uploading…"
                    : uploadProgress
                      ? `Uploading ${uploadProgress.done + 1}/${uploadProgress.total} · ${formatBytes(
                          uploadProgress.currentBytes
                        )}…`
                      : `✓ ${lastUpload?.name} · ${formatBytes(lastUpload?.size ?? 0)} stored`}
                </Text>
              </View>
            ) : null}

        <View style={styles.searchRow}>
          <View style={styles.searchBox}>
            <Ionicons name="search" color={theme.colors.textFaint} size={16} />
            <TextInput
              autoCapitalize="none"
              autoCorrect={false}
              onChangeText={setSearchQuery}
              placeholder="Search photos & videos"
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
            {GALLERY_FILTERS.map((item) => (
              <Pressable
                key={item.key}
                onPress={() => setFilter(item.key)}
                style={[styles.filterChip, filter === item.key && styles.filterChipActive]}
              >
                {item.icon ? (
                  <Ionicons
                    color={filter === item.key ? theme.colors.primary : theme.colors.textMuted}
                    name={item.icon}
                    size={12}
                  />
                ) : null}
                <Text
                  style={[
                    styles.filterChipText,
                    filter === item.key && styles.filterChipTextActive
                  ]}
                >
                  {item.label}
                </Text>
              </Pressable>
            ))}
          </ScrollView>
        </View>

        <View style={styles.pinchHint}>
          <Ionicons name="contract-outline" color={theme.colors.textFaint} size={12} />
          <Text style={styles.pinchHintText}>
            Pinch the grid to resize tiles · {tileMode === "random" ? "Random layout" : "Normal grid"}
          </Text>
        </View>

        {loading ? (
          <View style={styles.galleryState}>
            <ActivityIndicator color={theme.colors.primary} />
          </View>
        ) : totalPhotos === 0 ? (
          <View style={styles.statusPanel}>
            <Text style={styles.panelTitle}>
              {searchQuery !== "" || filter !== "all" ? "No matches" : "No photos yet"}
            </Text>
            <Text style={styles.panelBody}>
              {searchQuery !== "" || filter !== "all"
                ? "No photos match this search or filter."
                : "Photos from this device and backed-up photos will appear here. Tap + to add photos."}
            </Text>
          </View>
        ) : (
          <>
            {timeline.map((section) =>
              section.files.length === 0 ? null : (
                <View key={section.title}>
                  <View style={styles.timelineHeader}>
                    <Text style={styles.timelineTitle}>{section.title.toUpperCase()}</Text>
                    <Text style={styles.timelineCount}>
                      {section.files.length} {section.files.length === 1 ? "photo" : "photos"}
                    </Text>
                  </View>
                  <View {...pinchResponder.panHandlers} style={styles.photoGrid}>
                    {section.files.map((file, index) => {
                      const layout = tileLayoutFor(tileMode, tileScale, file.id, index);
                      return (
                      <Pressable
                        key={`server-${file.id}`}
                        onLongPress={() => {
                          if (!selecting) {
                            setSelecting(true);
                            setSelectedServer(new Set([file.id]));
                          } else {
                            toggleServerSelected(file.id);
                          }
                        }}
                        onPress={() =>
                          selecting ? toggleServerSelected(file.id) : openServerPhoto(file)
                        }
                        style={({ pressed }) => [
                          styles.photoCell,
                          { width: layout.width },
                          pressed && styles.pressed
                        ]}
                      >
                        {isVideo(file) ? (
                          <View style={[styles.videoTile, { aspectRatio: layout.aspectRatio }]}>
                            <Ionicons name="videocam" color={theme.colors.textFaint} size={28} />
                            <View style={styles.videoPlayBadge}>
                              <Ionicons name="play" color={theme.colors.onImage} size={14} />
                            </View>
                          </View>
                        ) : (
                          <PhotoThumb
                            aspectRatio={layout.aspectRatio}
                            source={serverThumbSource(file)}
                          />
                        )}
                        <View style={styles.photoStatusBadge}>
                          <Ionicons name="cloud-done" color={theme.colors.onImage} size={11} />
                        </View>
                        {!selecting && file.favorite ? (
                          <View style={styles.photoFavBadge}>
                            <Ionicons name="star" color={theme.colors.warning} size={11} />
                          </View>
                        ) : null}
                        {selecting ? (
                          <View
                            style={[
                              styles.photoCheck,
                              selectedServer.has(file.id) && styles.photoCheckOn
                            ]}
                          >
                            {selectedServer.has(file.id) ? (
                              <Ionicons name="checkmark" color={theme.colors.onAccent} size={12} />
                            ) : null}
                          </View>
                        ) : null}
                        {deletingId === file.id ? (
                          <View style={styles.photoBusy}>
                            <ActivityIndicator color={theme.colors.onImage} size="small" />
                          </View>
                        ) : null}
                      </Pressable>
                      );
                    })}
                  </View>
                </View>
              )
            )}
            {visibleLocalPhotos.length > 0 ? (
              <View>
                <View style={styles.timelineHeader}>
                  <Text style={styles.timelineTitle}>ON THIS DEVICE</Text>
                  <Text style={styles.timelineCount}>
                    {visibleLocalPhotos.length}{" "}
                    {visibleLocalPhotos.length === 1 ? "photo" : "photos"} pending
                  </Text>
                </View>
                <View {...pinchResponder.panHandlers} style={styles.photoGrid}>
                  {visibleLocalPhotos.map((photo, index) => {
                    const layout = tileLayoutFor(tileMode, tileScale, photo.assetId, index);
                    return (
                    <Pressable
                      key={`local-${photo.assetId}`}
                      onLongPress={() => {
                        if (!selecting) {
                          setSelecting(true);
                          setSelectedLocal(new Set([photo.uri]));
                        } else {
                          toggleLocalSelected(photo.uri);
                        }
                      }}
                      onPress={() =>
                        selecting ? toggleLocalSelected(photo.uri) : openLocalPhoto(photo)
                      }
                      style={({ pressed }) => [
                        styles.photoCell,
                        { width: layout.width },
                        pressed && styles.pressed
                      ]}
                    >
                      <PhotoThumb
                        aspectRatio={layout.aspectRatio}
                        source={{ uri: photo.displayUri ?? photo.uri }}
                      />
                      <Pressable
                        disabled={uploadingUri === photo.uri}
                        onPress={() => uploadLocalPhoto(photo)}
                        style={({ pressed }) => [
                          styles.photoStatusBadge,
                          styles.photoStatusBadgePending,
                          pressed && styles.pressed
                        ]}
                      >
                        {uploadingUri === photo.uri ? (
                          <ActivityIndicator color={theme.colors.onImage} size="small" />
                        ) : (
                          <Ionicons name="cloud-upload" color={theme.colors.onImage} size={11} />
                        )}
                      </Pressable>
                      {selecting ? (
                        <View
                          style={[
                            styles.photoCheck,
                            selectedLocal.has(photo.uri) && styles.photoCheckOn
                          ]}
                        >
                          {selectedLocal.has(photo.uri) ? (
                            <Ionicons name="checkmark" color={theme.colors.onAccent} size={12} />
                          ) : null}
                        </View>
                      ) : null}
                    </Pressable>
                    );
                  })}
                </View>
              </View>
            ) : null}
          </>
        )}
          </ScrollView>
        </View>

        {/* Collections card: album grid, or the open album's photos. */}
        <View style={{ width }}>
          <ScrollView
            contentContainerStyle={styles.galleryContent}
            refreshControl={
              <RefreshControl
                onRefresh={async () => {
                  try {
                    await refresh();
                    if (openAlbum) {
                      setOpenAlbum(await getAlbum(token, openAlbum.album.id));
                    }
                  } catch (error) {
                    Alert.alert("Refresh failed", error instanceof Error ? error.message : "Try again.");
                  }
                }}
                refreshing={loading}
                tintColor={theme.colors.primary}
              />
            }
          >
            {openAlbum ? (
              <>
                <View style={styles.albumDetailHeader}>
                  <Pressable
                    onPress={() => setOpenAlbum(null)}
                    style={({ pressed }) => [styles.backButton, pressed && styles.pressed]}
                  >
                    <Ionicons name="arrow-back" color={theme.colors.primary} size={20} />
                  </Pressable>
                  <View style={styles.albumDetailTitleWrap}>
                    <Text style={styles.albumDetailTitle}>{openAlbum.album.name}</Text>
                    <Text style={styles.albumDetailSubtitle}>
                      {openAlbum.album.photoCount} {openAlbum.album.photoCount === 1 ? "photo" : "photos"}
                    </Text>
                  </View>
                  <Pressable
                    onPress={() => openRenameAlbum(openAlbum.album)}
                    style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
                  >
                    <Ionicons name="pencil" color={theme.colors.primary} size={18} />
                  </Pressable>
                  <Pressable
                    onPress={() => confirmDeleteAlbum(openAlbum.album)}
                    style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
                  >
                    <Ionicons name="trash" color={theme.colors.danger} size={18} />
                  </Pressable>
                </View>
                <Pressable
                  onPress={openAddPhotos}
                  style={({ pressed }) => [styles.addToAlbumButton, pressed && styles.pressed]}
                >
                  <Ionicons name="images-outline" color={theme.colors.primary} size={16} />
                  <Text style={styles.addToAlbumText}>Add photos</Text>
                </Pressable>
                {openAlbum.photos.length === 0 ? (
                  <View style={styles.statusPanel}>
                    <Text style={styles.panelTitle}>No photos in this album</Text>
                    <Text style={styles.panelBody}>
                      Tap "Add photos" to pick photos from the gallery for this album.
                    </Text>
                  </View>
                ) : (
                  <View style={styles.photoGrid}>
                    {openAlbum.photos.map((photo) => (
                      <Pressable
                        key={`album-${photo.id}`}
                        onPress={() => openAlbumPhoto(photo)}
                        style={({ pressed }) => [styles.photoCell, pressed && styles.pressed]}
                      >
                        <PhotoThumb source={serverThumbSource(photo)} />
                        <Pressable
                          onPress={() => toggleFavorite(photo)}
                          style={({ pressed }) => [styles.favBadge, pressed && styles.pressed]}
                        >
                          <Ionicons
                            color={photo.favorite ? theme.colors.warning : theme.colors.onImage}
                            name={photo.favorite ? "star" : "star-outline"}
                            size={14}
                          />
                        </Pressable>
                        <Pressable
                          onPress={() => removePhotoFromAlbum(photo)}
                          style={({ pressed }) => [styles.trashBadge, pressed && styles.pressed]}
                        >
                          <Ionicons name="close-circle" color={theme.colors.onImage} size={14} />
                        </Pressable>
                      </Pressable>
                    ))}
                  </View>
                )}
              </>
            ) : (
              <>
                <View style={styles.collectionsHeader}>
                  <Text style={styles.panelTitle}>Albums</Text>
                  <Pressable
                    onPress={openCreateAlbum}
                    style={({ pressed }) => [styles.createAlbumButton, pressed && styles.pressed]}
                  >
                    <Ionicons name="add" color={theme.colors.onAccent} size={16} />
                    <Text style={styles.createAlbumText}>New album</Text>
                  </Pressable>
                </View>
                {albums.length === 0 ? (
                  <View style={styles.statusPanel}>
                    <Text style={styles.panelTitle}>No albums yet</Text>
                    <Text style={styles.panelBody}>
                      Create an album to group your backed-up photos, then add photos to it.
                    </Text>
                  </View>
                ) : (
                  <View style={styles.albumGrid}>
                    {albums.map((album) => (
                      <Pressable
                        key={album.id}
                        onPress={() => openAlbumDetail(album)}
                        style={({ pressed }) => [styles.albumTile, pressed && styles.pressed]}
                      >
                        <View style={styles.albumCover}>
                          {album.coverFileId !== 0 ? (
                            <PhotoThumb source={serverThumbSource({ id: album.coverFileId } as BackedUpFile)} />
                          ) : (
                            <View style={styles.albumCoverEmpty}>
                              <Ionicons name="images-outline" color={theme.colors.textFaint} size={28} />
                            </View>
                          )}
                        </View>
                        <View style={styles.albumTileInfo}>
                          <Text numberOfLines={1} style={styles.albumTileName}>
                            {album.name}
                          </Text>
                          <Text style={styles.albumTileCount}>
                            {album.photoCount} {album.photoCount === 1 ? "photo" : "photos"}
                          </Text>
                        </View>
                        <View style={styles.albumTileActions}>
                          <Pressable
                            onPress={() => openRenameAlbum(album)}
                            style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
                          >
                            <Ionicons name="pencil" color={theme.colors.primary} size={16} />
                          </Pressable>
                          <Pressable
                            onPress={() => confirmDeleteAlbum(album)}
                            style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
                          >
                            <Ionicons name="trash" color={theme.colors.danger} size={16} />
                          </Pressable>
                        </View>
                      </Pressable>
                    ))}
                  </View>
                )}
              </>
            )}
          </ScrollView>
        </View>
      </ScrollView>

      {!selecting ? (
        <Pressable
          accessibilityLabel="Add to BitBites"
          accessibilityRole="button"
          disabled={picking || uploadingUri !== null || uploadProgress !== null || albumBusy}
          onPress={() => setFabSheetOpen(true)}
          style={({ pressed }) => [
            styles.fab,
            (picking || uploadingUri !== null || uploadProgress !== null || albumBusy) &&
              styles.disabled,
            pressed && styles.pressed
          ]}
        >
          <Ionicons name="add" color={theme.colors.onAccent} size={30} />
        </Pressable>
      ) : null}

      {/* Add sheet: one tap on the + opens the choices instead of doing a
          single hidden action. */}
      <Modal
        animationType="fade"
        onRequestClose={() => setFabSheetOpen(false)}
        transparent
        visible={fabSheetOpen}
      >
        <View style={styles.sheetOverlay}>
          <Pressable onPress={() => setFabSheetOpen(false)} style={StyleSheet.absoluteFill} />
          <View style={styles.fabSheet}>
            <View style={styles.sheetHandle} />
            <Text style={styles.fabSheetTitle}>Add to BitBites</Text>
            {[
              {
                label: "Take photo",
                icon: "camera" as const,
                onPress: takePhoto
              },
              {
                label: "Record video",
                icon: "videocam" as const,
                onPress: recordVideo
              },
              {
                label: "Select files",
                icon: "images" as const,
                onPress: () => {
                  setFabSheetOpen(false);
                  addPhotos();
                }
              },
              {
                label: "Create album",
                icon: "albums" as const,
                onPress: () => {
                  setFabSheetOpen(false);
                  openCreateAlbum();
                  goToCard(1);
                }
              }
            ].map((action) => (
              <Pressable
                key={action.label}
                onPress={() => {
                  setFabSheetOpen(false);
                  action.onPress();
                }}
                style={({ pressed }) => [styles.fabSheetAction, pressed && styles.pressed]}
              >
                <View style={styles.fabSheetIcon}>
                  <Ionicons color={theme.colors.primary} name={action.icon} size={18} />
                </View>
                <Text style={styles.fabSheetActionText}>{action.label}</Text>
              </Pressable>
            ))}
          </View>
        </View>
      </Modal>

      {viewingIndex !== null && viewingPhoto ? (
        <PhotoViewer
          index={viewingIndex}
          onClose={() => {
            setViewingIndex(null);
            setViewingAlbumId(null);
          }}
          onDelete={confirmDeleteFromViewer}
          onNavigate={(index) => setViewingIndex(index)}
          photos={viewerPhotos}
          token={token}
        />
      ) : null}

      {/* Create / rename album modal. */}
      <Modal
        animationType="slide"
        onRequestClose={() => setAlbumModal(null)}
        transparent
        visible={albumModal !== null}
      >
        <KeyboardAvoidingView
          behavior={Platform.OS === "ios" ? "padding" : undefined}
          style={styles.modalOverlay}
        >
          <View style={styles.modalCard}>
            <Text style={styles.modalTitle}>
              {albumModal?.mode === "rename" ? "Rename album" : "New album"}
            </Text>
            <TextInput
              autoFocus
              onChangeText={setAlbumName}
              onSubmitEditing={saveAlbum}
              placeholder="Album name"
              placeholderTextColor={theme.colors.textFaint}
              style={styles.input}
              value={albumName}
            />
            <View style={styles.modalActions}>
              <Pressable
                onPress={() => setAlbumModal(null)}
                style={({ pressed }) => [styles.secondaryButton, pressed && styles.pressed]}
              >
                <Text style={styles.secondaryText}>Cancel</Text>
              </Pressable>
              <Pressable
                disabled={albumBusy}
                onPress={saveAlbum}
                style={({ pressed }) => [styles.primaryButton, pressed && styles.pressed]}
              >
                {albumBusy ? (
                  <ActivityIndicator color={theme.colors.onAccent} />
                ) : (
                  <Text style={styles.primaryText}>
                    {albumModal?.mode === "rename" ? "Rename" : "Create"}
                  </Text>
                )}
              </Pressable>
            </View>
          </View>
        </KeyboardAvoidingView>
      </Modal>

      {/* Add photos to the open album: pick from every backed-up photo. */}
      <Modal
        animationType="slide"
        onRequestClose={() => setAddPhotosOpen(false)}
        transparent
        visible={addPhotosOpen && openAlbum !== null}
      >
        <View style={styles.modalOverlay}>
          <View style={styles.pickerCard}>
            <View style={styles.pickerHeader}>
              <Text style={styles.modalTitle}>Add to {openAlbum?.album.name}</Text>
              <Pressable
                onPress={() => setAddPhotosOpen(false)}
                style={({ pressed }) => [styles.iconButton, pressed && styles.pressed]}
              >
                <Ionicons name="close" color={theme.colors.textMuted} size={20} />
              </Pressable>
            </View>
            <ScrollView style={styles.pickerScroll}>
              {serverPhotos.length === 0 ? (
                <Text style={styles.hintText}>No backed-up photos to add yet.</Text>
              ) : (
                <View style={styles.photoGrid}>
                  {serverPhotos.map((file) => {
                    const selected = pickerSelected.has(file.id);
                    const inAlbum = openAlbum?.photos.some((p) => p.id === file.id) ?? false;
                    return (
                      <Pressable
                        key={`pick-${file.id}`}
                        onPress={() => togglePickerPhoto(file.id)}
                        style={({ pressed }) => [styles.photoCell, pressed && styles.pressed]}
                      >
                        <PhotoThumb source={serverThumbSource(file)} />
                        {inAlbum ? (
                          <View style={styles.pickerInAlbum}>
                            <Ionicons name="checkmark-done" color={theme.colors.onImage} size={12} />
                          </View>
                        ) : (
                          <View style={[styles.pickerCheck, selected && styles.pickerCheckOn]}>
                            {selected ? (
                              <Ionicons name="checkmark" color={theme.colors.onImage} size={12} />
                            ) : null}
                          </View>
                        )}
                      </Pressable>
                    );
                  })}
                </View>
              )}
            </ScrollView>
            <Pressable
              disabled={albumBusy || pickerSelected.size === 0}
              onPress={confirmAddPhotos}
              style={({ pressed }) => [
                styles.primaryButton,
                (albumBusy || pickerSelected.size === 0) && styles.disabled,
                pressed && styles.pressed
              ]}
            >
              {albumBusy ? (
                <ActivityIndicator color={theme.colors.onAccent} />
              ) : (
                <Text style={styles.primaryText}>
                  Add {pickerSelected.size} {pickerSelected.size === 1 ? "photo" : "photos"}
                </Text>
              )}
            </Pressable>
          </View>
        </View>
      </Modal>
    </View>
  );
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

type ViewerPhoto =
  | { kind: "server"; file: BackedUpFile }
  | { kind: "local"; photo: LocalPhoto };

const MAX_ZOOM = 4;

function PhotoThumb({ source, aspectRatio }: { source: ImageSourcePropType; aspectRatio?: number }) {
  const { styles, theme } = useThemeStyles(createStyles);
  const [status, setStatus] = useState<"loading" | "loaded" | "error">("loading");

  return (
    <View style={[styles.photoThumb, aspectRatio !== undefined && { aspectRatio }]}>
      <Image
        onError={() => setStatus("error")}
        onLoad={() => setStatus("loaded")}
        onLoadStart={() => setStatus("loading")}
        source={source}
        style={styles.photoThumbImage}
      />
      {status === "loading" ? (
        <View style={styles.photoThumbOverlay}>
          <ActivityIndicator color={theme.colors.primary} size="small" />
        </View>
      ) : null}
      {status === "error" ? (
        <View style={styles.photoThumbOverlay}>
          <Ionicons name="image-outline" color={theme.colors.textFaint} size={24} />
        </View>
      ) : null}
    </View>
  );
}

function clamp(value: number, min: number, max: number) {
  return Math.min(max, Math.max(min, value));
}

function touchesDistance(event: GestureResponderEvent) {
  const touches = event.nativeEvent.touches;
  if (!touches || touches.length < 2) {
    return 0;
  }
  const [first, second] = touches;
  return Math.hypot(first.pageX - second.pageX, first.pageY - second.pageY);
}

function ZoomableImage({ source, onTap }: { source: ImageSourcePropType; onTap: () => void }) {
  const { styles, theme } = useThemeStyles(createStyles);
  const [scale, setScale] = useState(1);
  const [translate, setTranslate] = useState({ x: 0, y: 0 });
  const [status, setStatus] = useState<"loading" | "loaded" | "error">("loading");
  const [dataUri, setDataUri] = useState<string | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const stateRef = useRef({ scale: 1, translate: { x: 0, y: 0 } });
  const layoutRef = useRef({ width: 0, height: 0 });
  const gestureRef = useRef({
    startScale: 1,
    startDistance: 0,
    startTranslate: { x: 0, y: 0 }
  });

  // The native image loader can fail to authenticate or stream larger photos.
  // As a fallback we fetch the bytes ourselves (the same request the upload
  // uses, which is proven to work) and hand the image loader a data URI.
  async function loadViaFetch() {
    const uri =
      typeof source === "object" && source !== null && !Array.isArray(source)
        ? source.uri
        : undefined;
    if (typeof uri !== "string" || !/^https?:\/\//.test(uri)) {
      setStatus("error");
      return;
    }
    try {
      const response = await fetch(uri);
      if (!response.ok) {
        throw new Error(`HTTP ${response.status}`);
      }
      const blob = await response.blob();
      const dataUrl = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(reader.result as string);
        reader.onerror = () => reject(reader.error);
        reader.readAsDataURL(blob);
      });
      setDataUri(dataUrl);
      setStatus("loaded");
    } catch {
      setStatus("error");
    }
  }

  function handleLoadError() {
    // Only fall back to a manual fetch once per reload; if the data URI itself
    // fails there is nothing else to try.
    if (dataUri !== null) {
      setStatus("error");
      return;
    }
    loadViaFetch();
  }

  function retry() {
    setDataUri(null);
    setStatus("loading");
    setReloadKey((key) => key + 1);
  }

  const effectiveSource = dataUri ? { uri: dataUri } : source;

  function setZoom(nextScale: number, nextTranslate: { x: number; y: number }) {
    stateRef.current = { scale: nextScale, translate: nextTranslate };
    setScale(nextScale);
    setTranslate(nextTranslate);
  }

  function resetZoom() {
    setZoom(1, { x: 0, y: 0 });
  }

  function clampTranslate(x: number, y: number, currentScale: number) {
    const maxX = Math.max(0, ((currentScale - 1) * layoutRef.current.width) / 2);
    const maxY = Math.max(0, ((currentScale - 1) * layoutRef.current.height) / 2);
    return { x: clamp(x, -maxX, maxX), y: clamp(y, -maxY, maxY) };
  }

  const panResponder = useMemo(
    () =>
      PanResponder.create({
        onStartShouldSetPanResponder: () => false,
        onMoveShouldSetPanResponder: (_event, gesture) => {
          if (gesture.numberActiveTouches === 2) {
            return true;
          }
          return gesture.numberActiveTouches === 1 && stateRef.current.scale > 1;
        },
        onPanResponderGrant: (event) => {
          const base = gestureRef.current;
          base.startScale = stateRef.current.scale;
          base.startDistance = touchesDistance(event);
          base.startTranslate = { ...stateRef.current.translate };
        },
        onPanResponderMove: (event, gesture) => {
          const base = gestureRef.current;
          if (gesture.numberActiveTouches >= 2) {
            const dist = touchesDistance(event);
            if (base.startDistance > 0 && dist > 0) {
              const nextScale = clamp(
                base.startScale * (dist / base.startDistance),
                1,
                MAX_ZOOM
              );
              const maxX = Math.max(0, ((nextScale - 1) * layoutRef.current.width) / 2);
              const maxY = Math.max(0, ((nextScale - 1) * layoutRef.current.height) / 2);
              setZoom(nextScale, {
                x: clamp(base.startTranslate.x, -maxX, maxX),
                y: clamp(base.startTranslate.y, -maxY, maxY)
              });
            }
          } else if (stateRef.current.scale > 1) {
            setZoom(
              stateRef.current.scale,
              clampTranslate(
                base.startTranslate.x + gesture.dx,
                base.startTranslate.y + gesture.dy,
                stateRef.current.scale
              )
            );
          }
        },
        onPanResponderRelease: () => {},
        onPanResponderTerminate: () => {}
      }),
    []
  );

  function handleTap() {
    if (stateRef.current.scale > 1) {
      resetZoom();
    } else {
      onTap();
    }
  }

  return (
    <Pressable onPress={handleTap} style={styles.zoomArea}>
      <View
        {...panResponder.panHandlers}
        onLayout={(event) => {
          layoutRef.current = {
            width: event.nativeEvent.layout.width,
            height: event.nativeEvent.layout.height
          };
        }}
        style={styles.zoomArea}
      >
        {status === "error" ? (
          <View style={styles.viewerState}>
            <Ionicons name="alert-circle-outline" color={theme.colors.textFaint} size={44} />
            <Text style={styles.viewerStateText}>Couldn't load this image</Text>
            <Pressable
              onPress={retry}
              style={({ pressed }) => [styles.viewerRetryButton, pressed && styles.pressed]}
            >
              <Text style={styles.viewerRetryText}>Try again</Text>
            </Pressable>
          </View>
        ) : (
          <>
            <Image
              key={reloadKey}
              onError={handleLoadError}
              onLoad={() => setStatus("loaded")}
              onLoadStart={() => setStatus("loading")}
              resizeMode="contain"
              source={effectiveSource}
              style={[
                styles.viewerImage,
                { opacity: status === "loaded" ? 1 : 0 },
                {
                  transform: [
                    { translateX: translate.x },
                    { translateY: translate.y },
                    { scale }
                  ]
                }
              ]}
            />
            {status === "loading" ? (
              <View style={styles.viewerState}>
                <ActivityIndicator color={theme.colors.onImage} size="large" />
                <Text style={styles.viewerStateText}>Loading…</Text>
              </View>
            ) : null}
          </>
        )}
      </View>
    </Pressable>
  );
}

// shortHash renders the start of a SHA-256 digest for display; the full hash
// is shown by the verify action.
function shortHash(sha256: string) {
  return sha256.length > 12 ? `${sha256.slice(0, 12)}…` : sha256;
}

// ServerVideo streams a backed-up video in the viewer with play/pause and a
// loading indicator, matching how the music player streams audio. Playback
// failures surface through the player's statusChange event (there is no
// onError prop on VideoView).
function ServerVideo({ source }: { source: ImageSourcePropType }) {
  const { styles, theme } = useThemeStyles(createStyles);
  const uri = typeof source === "object" && source !== null && "uri" in source ? source.uri : "";
  const player = useVideoPlayer(uri || null, (instance) => {
    instance.play();
  });
  const { status } = useEvent(player, "statusChange", { status: "idle" as const });
  const error = status === "error";

  return (
    <View style={styles.videoContainer}>
      {error ? (
        <View style={styles.videoError}>
          <Ionicons name="alert-circle-outline" color={theme.colors.textFaint} size={40} />
          <Text style={styles.videoErrorText}>Could not play this video</Text>
        </View>
      ) : (
        <VideoView
          player={player}
          style={styles.videoPlayer}
          contentFit="contain"
          nativeControls
        />
      )}
    </View>
  );
}

function PhotoViewer({
  photos,
  index,
  token,
  onClose,
  onNavigate,
  onDelete
}: {
  photos: ViewerPhoto[];
  index: number;
  token: string;
  onClose: () => void;
  onNavigate: (index: number) => void;
  onDelete: () => void;
}) {
  const { styles, theme } = useThemeStyles(createStyles);
  const { width, height } = useWindowDimensions();
  const scrollRef = useRef<ScrollView>(null);
  const photo = photos[index];
  const [verifying, setVerifying] = useState(false);
  const [verifyResult, setVerifyResult] = useState<"verified" | "corrupt" | null>(null);

  useEffect(() => {
    scrollRef.current?.scrollTo({ x: width * index, y: 0, animated: false });
    // Reset the per-photo verification state when navigating between photos.
    setVerifyResult(null);
    setVerifying(false);
  }, [index, width]);

  if (!photo) {
    return null;
  }

  async function verifyIntegrity() {
    if (photo.kind !== "server") {
      return;
    }
    setVerifying(true);
    setVerifyResult(null);
    try {
      const result = await getFileHash(token, photo.file.id);
      setVerifyResult(result.verified ? "verified" : "corrupt");
    } catch (error) {
      Alert.alert(
        "Verification failed",
        error instanceof Error ? error.message : "Could not verify this photo."
      );
    } finally {
      setVerifying(false);
    }
  }

  // openInMaps opens the device's maps app at the photo's GPS coordinates.
  function openInMaps() {
    if (photo.kind !== "server" || photo.file.lat == null || photo.file.lon == null) {
      return;
    }
    const url = `https://maps.google.com/?q=${photo.file.lat},${photo.file.lon}`;
    Linking.openURL(url).catch(() =>
      Alert.alert("Could not open maps", "No maps app is available on this device.")
    );
  }

  function sourceFor(item: ViewerPhoto): ImageSourcePropType {
    if (item.kind === "server") {
      const uri = fileContentUrl(item.file.id);
      return { uri: `${uri}?token=${encodeURIComponent(token)}` };
    }
    return { uri: item.photo.displayUri ?? item.photo.uri };
  }

  // downloadServerPhoto fetches a backed-up photo into the app cache so it can
  // be shared or saved to the photo library. Returns null on failure.
  async function downloadServerPhoto(file: BackedUpFile) {
    const url = `${fileContentUrl(file.id)}?token=${encodeURIComponent(token)}`;
    try {
      const download = await File.downloadFileAsync(
        url,
        new File(Paths.cache, sanitizeFileName(file.name)),
        { idempotent: true }
      );
      return download.uri;
    } catch {
      return null;
    }
  }

  async function sharePhoto() {
    if (photo.kind !== "server") {
      return;
    }
    if (Platform.OS === "web") {
      await Linking.openURL(`${fileContentUrl(photo.file.id)}?token=${encodeURIComponent(token)}`);
      return;
    }
    const uri = await downloadServerPhoto(photo.file);
    if (!uri) {
      Alert.alert("Could not share photo", "Downloading the photo failed.");
      return;
    }
    if (!(await Sharing.isAvailableAsync())) {
      Alert.alert("No app available", "No app on this device can share this file.");
      return;
    }
    await Sharing.shareAsync(uri, {
      mimeType: photo.file.contentType,
      dialogTitle: `Share ${photo.file.name}`
    });
  }

  async function saveToPhotos() {
    if (photo.kind !== "server") {
      return;
    }
    if (Platform.OS === "web") {
      await Linking.openURL(`${fileContentUrl(photo.file.id)}?token=${encodeURIComponent(token)}`);
      return;
    }
    const uri = await downloadServerPhoto(photo.file);
    if (!uri) {
      Alert.alert("Could not save photo", "Downloading the photo failed.");
      return;
    }
    const permission = await MediaLibrary.requestPermissionsAsync(true, ["photo"]);
    if (!permission.granted) {
      Alert.alert("Permission denied", "Allow photo library access to save photos.");
      return;
    }
    await MediaLibrary.saveToLibraryAsync(uri);
    Alert.alert("Saved", `"${photo.file.name}" was saved to your photo library.`);
  }

  return (
    <Modal animationType="fade" onRequestClose={onClose} transparent visible>
      <View style={styles.viewerBackdrop}>
        <ScrollView
          contentOffset={{ x: width * index, y: 0 }}
          horizontal
          onMomentumScrollEnd={(event) => {
            const page = Math.round(event.nativeEvent.contentOffset.x / width);
            if (page !== index) {
              onNavigate(clamp(page, 0, photos.length - 1));
            }
          }}
          pagingEnabled
          ref={scrollRef}
          showsHorizontalScrollIndicator={false}
          style={styles.viewerPager}
        >
          {photos.map((item, pageIndex) => (
            <View key={pageIndex} style={[styles.viewerPage, { width, height }]}>
              {item.kind === "server" && isVideo(item.file) ? (
                <ServerVideo source={sourceFor(item)} />
              ) : (
                <ZoomableImage onTap={onClose} source={sourceFor(item)} />
              )}
            </View>
          ))}
        </ScrollView>

        <View style={styles.viewerHeader}>
          <Text numberOfLines={1} style={styles.viewerTitle}>
            {photo.kind === "server" ? photo.file.name : photo.photo.fileName}
          </Text>
          <View style={styles.viewerHeaderActions}>
            {photo.kind === "server" ? (
              <>
                {photo.file.lat !== null &&
                photo.file.lat !== undefined &&
                photo.file.lon !== null &&
                photo.file.lon !== undefined ? (
                  <Pressable
                    onPress={openInMaps}
                    style={({ pressed }) => [styles.viewerIconButton, pressed && styles.pressed]}
                  >
                    <Ionicons name="map-outline" color={theme.colors.onImage} size={20} />
                  </Pressable>
                ) : null}
                <Pressable
                  onPress={sharePhoto}
                  style={({ pressed }) => [styles.viewerIconButton, pressed && styles.pressed]}
                >
                  <Ionicons name="share-outline" color={theme.colors.onImage} size={20} />
                </Pressable>
                <Pressable
                  onPress={saveToPhotos}
                  style={({ pressed }) => [styles.viewerIconButton, pressed && styles.pressed]}
                >
                  <Ionicons name="download-outline" color={theme.colors.onImage} size={20} />
                </Pressable>
                <Pressable
                  onPress={onDelete}
                  style={({ pressed }) => [styles.viewerIconButton, pressed && styles.pressed]}
                >
                  <Ionicons name="trash" color={theme.colors.onImage} size={20} />
                </Pressable>
              </>
            ) : null}
            <Pressable
              onPress={onClose}
              style={({ pressed }) => [styles.viewerIconButton, pressed && styles.pressed]}
            >
              <Ionicons name="close" color={theme.colors.onImage} size={24} />
            </Pressable>
          </View>
        </View>

        <View style={styles.viewerFooter}>
          <View style={styles.viewerFooterInfo}>
            {photo.kind === "server" ? (
              <>
                <Text style={styles.viewerMeta}>{photo.file.contentType}</Text>
                <Text style={styles.viewerMeta}>{formatBytes(photo.file.size)}</Text>
                <Text style={styles.viewerMeta}>
                  {new Date(photo.file.createdAt).toLocaleString()}
                </Text>
                <View style={styles.viewerHashRow}>
                  <Text style={styles.viewerHash}>
                    sha256 {shortHash(photo.file.sha256)}
                  </Text>
                  <Pressable
                    disabled={verifying}
                    onPress={verifyIntegrity}
                    style={({ pressed }) => [styles.viewerVerifyButton, pressed && styles.pressed]}
                  >
                    {verifying ? (
                      <ActivityIndicator color={theme.colors.onImage} size="small" />
                    ) : verifyResult === "verified" ? (
                      <Text style={styles.viewerVerifyText}>✓ Intact</Text>
                    ) : verifyResult === "corrupt" ? (
                      <Text style={styles.viewerVerifyBad}>✗ Mismatch</Text>
                    ) : (
                      <Text style={styles.viewerVerifyText}>Verify</Text>
                    )}
                  </Pressable>
                </View>
              </>
            ) : (
              <Text style={styles.viewerMeta}>{photo.photo.mimeType}</Text>
            )}
          </View>
          <Text style={styles.viewerCounter}>
            {index + 1} / {photos.length}
          </Text>
        </View>
      </View>
    </Modal>
  );
}

function DocumentsScreen({ user, token }: { user: AuthUser; token: string }) {
  const { styles, theme } = useThemeStyles(createStyles);
  const [folders, setFolders] = useState<Folder[]>([]);
  const [files, setFiles] = useState<BackedUpFile[]>([]);
  const [loading, setLoading] = useState(true);
  const [uploading, setUploading] = useState(false);
  const [openingId, setOpeningId] = useState<number | null>(null);
  const [deletingId, setDeletingId] = useState<number | null>(null);
  const [folderModal, setFolderModal] = useState(false);
  const [folderName, setFolderName] = useState("");
  const [creatingFolder, setCreatingFolder] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const [docFilter, setDocFilter] = useState<DocFilter>("all");
  const [importSheetOpen, setImportSheetOpen] = useState(false);
  const [downloadingId, setDownloadingId] = useState<number | null>(null);
  const [renameTarget, setRenameTarget] = useState<
    | { kind: "file"; file: BackedUpFile }
    | { kind: "folder"; folder: Folder }
    | null
  >(null);
  const [renameName, setRenameName] = useState("");
  const [renaming, setRenaming] = useState(false);
  // stack of {id, name} for the folders the user has drilled into; empty = root.
  const [stack, setStack] = useState<{ id: number; name: string }[]>([]);

  async function refresh() {
    const [foldersResponse, filesResponse] = await Promise.all([
      listFolders(token),
      listFiles(token)
    ]);
    setFolders(foldersResponse.folders ?? []);
    setFiles(filesResponse.files ?? []);
  }

  useEffect(() => {
    refresh()
      .catch((error) =>
        Alert.alert("Could not load documents", error instanceof Error ? error.message : "Try again.")
      )
      .finally(() => setLoading(false));
  }, [token]);

  const currentFolderId = stack.length > 0 ? stack[stack.length - 1].id : null;
  const query = searchQuery.trim().toLowerCase();
  // Search + status filters apply to the current folder and to recents.
  const matchesDocument = (file: BackedUpFile) => {
    if (query !== "" && !`${file.name} ${file.title ?? ""}`.toLowerCase().includes(query)) {
      return false;
    }
    if (docFilter === "favorites" && !file.favorite) {
      return false;
    }
    if (docFilter === "pending") {
      // Server documents are already backed up.
      return false;
    }
    return true;
  };
  // listFiles is newest-first, so the most recent documents come straight off the top.
  const allDocuments = files.filter(isDocument);
  const docCount = allDocuments.length;
  const folderCount = folders.length;
  const recentDocuments = allDocuments.filter(matchesDocument).slice(0, 10);
  const childFolders = folders.filter(
    (folder) => (folder.parentId ?? null) === currentFolderId
  );
  const folderDocuments = allDocuments.filter(
    (file) => (file.folderId ?? null) === currentFolderId && matchesDocument(file)
  );

  // folderStats summarizes a folder's direct documents for its subtitle.
  function folderStats(folderId: number) {
    const docs = allDocuments.filter((file) => (file.folderId ?? null) === folderId);
    const bytes = docs.reduce((sum, file) => sum + file.size, 0);
    return { count: docs.length, bytes };
  }

  function showFolderMenu(folder: Folder) {
    Alert.alert(folder.name, undefined, [
      { text: "Rename", onPress: () => startRename({ kind: "folder", folder }) },
      { text: "Delete", style: "destructive", onPress: () => confirmDeleteFolder(folder) },
      { text: "Cancel", style: "cancel" }
    ]);
  }

  function showDocumentMenu(file: BackedUpFile) {
    Alert.alert(file.name, undefined, [
      { text: "Open", onPress: () => openDocument(file) },
      {
        text: file.favorite ? "Remove favorite" : "Favorite",
        onPress: () => toggleFavorite(file)
      },
      { text: "Rename", onPress: () => startRename({ kind: "file", file }) },
      { text: "Download", onPress: () => downloadDocument(file) },
      { text: "Delete", style: "destructive", onPress: () => confirmDeleteDocument(file) },
      { text: "Cancel", style: "cancel" }
    ]);
  }

  function renderFolderRow(folder: Folder) {
    const stats = folderStats(folder.id);
    return (
      <View key={folder.id} style={styles.docRowCompact}>
        <Pressable
          onPress={() => enterFolder(folder)}
          style={({ pressed }) => [styles.docMain, pressed && styles.pressed]}
        >
          <View style={styles.docTypeIcon}>
            <Ionicons name="folder" color={theme.colors.folder} size={18} />
          </View>
          <View style={styles.userInfo}>
            <Text numberOfLines={1} style={styles.userName}>
              {folder.name}
            </Text>
            <Text style={styles.userRole}>
              {stats.count} {stats.count === 1 ? "document" : "documents"} ·{" "}
              {formatBytes(stats.bytes)}
            </Text>
          </View>
          <Pressable
            onPress={() => showFolderMenu(folder)}
            style={({ pressed }) => [styles.moreButton, pressed && styles.pressed]}
          >
            <Ionicons name="ellipsis-horizontal" color={theme.colors.textMuted} size={18} />
          </Pressable>
        </Pressable>
      </View>
    );
  }

  function enterFolder(folder: Folder) {
    setStack((prev) => [...prev, { id: folder.id, name: folder.name }]);
  }

  async function addDocuments() {
    setUploading(true);
    try {
      const result = await DocumentPicker.getDocumentAsync({
        copyToCacheDirectory: true,
        multiple: true
      });
      if (result.canceled || result.assets.length === 0) {
        return;
      }
      let failed = 0;
      for (const asset of result.assets) {
        try {
          const name = asset.name ?? `document-${Date.now()}`;
          const created = await uploadFile(token, {
            uri: asset.uri,
            name,
            mimeType: asset.mimeType ?? "application/octet-stream"
          });
          // Drop the document into the folder the user is currently viewing.
          if (currentFolderId !== null) {
            await moveFile(token, created.file.id, currentFolderId);
          }
        } catch {
          failed += 1;
        }
      }
      await refresh();
      if (failed > 0) {
        Alert.alert(
          "Some uploads failed",
          `${failed} of ${result.assets.length} selected documents could not be uploaded.`
        );
      }
    } catch (error) {
      Alert.alert(
        "Could not open document picker",
        error instanceof Error ? error.message : "Try again."
      );
    } finally {
      setUploading(false);
    }
  }

  async function openDocument(file: BackedUpFile) {
    setOpeningId(file.id);
    try {
      const url = `${fileContentUrl(file.id)}?token=${encodeURIComponent(token)}`;
      if (Platform.OS === "web") {
        await Linking.openURL(url);
        return;
      }
      // Download to the app cache, then hand the file to the OS so the user
      // can open it in whatever app handles the type (PDF viewer, Files, …).
      // idempotent overwrites the cached copy from a previous open, so the
      // same document can be opened again without a "destination exists" error.
      const download = await File.downloadFileAsync(
        url,
        new File(Paths.cache, sanitizeFileName(file.name)),
        { idempotent: true }
      );
      if (!(await Sharing.isAvailableAsync())) {
        Alert.alert("No app available", "No app on this device can open this file type.");
        return;
      }
      await Sharing.shareAsync(download.uri, {
        mimeType: file.contentType,
        dialogTitle: `Open ${file.name}`
      });
    } catch (error) {
      Alert.alert(
        "Could not open document",
        error instanceof Error ? error.message : "Try again."
      );
    } finally {
      setOpeningId(null);
    }
  }

  function confirmDeleteFolder(folder: Folder) {
    Alert.alert(
      "Delete folder",
      `Delete "${folder.name}" and its subfolders? Files inside move back to the root folder.`,
      [
        { text: "Cancel", style: "cancel" },
        { text: "Delete", style: "destructive", onPress: () => removeFolder(folder) }
      ]
    );
  }

  async function removeFolder(folder: Folder) {
    setDeletingId(folder.id);
    try {
      await deleteFolder(token, folder.id);
      await refresh();
    } catch (error) {
      Alert.alert(
        "Could not delete folder",
        error instanceof Error ? error.message : "Try again."
      );
    } finally {
      setDeletingId(null);
    }
  }

  function confirmDeleteDocument(file: BackedUpFile) {
    Alert.alert("Delete document", `Remove "${file.name}" from the server?`, [
      { text: "Cancel", style: "cancel" },
      { text: "Delete", style: "destructive", onPress: () => removeDocument(file) }
    ]);
  }

  async function removeDocument(file: BackedUpFile) {
    setDeletingId(file.id);
    try {
      await deleteFile(token, file.id);
      await refresh();
    } catch (error) {
      Alert.alert(
        "Could not delete document",
        error instanceof Error ? error.message : "Try again."
      );
    } finally {
      setDeletingId(null);
    }
  }

  async function createNewFolder() {
    const name = folderName.trim();
    if (!name) {
      return;
    }
    setCreatingFolder(true);
    try {
      await createFolder(token, name, currentFolderId);
      setFolderName("");
      setFolderModal(false);
      await refresh();
    } catch (error) {
      Alert.alert(
        "Could not create folder",
        error instanceof Error ? error.message : "Try again."
      );
    } finally {
      setCreatingFolder(false);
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

  async function downloadDocument(file: BackedUpFile) {
    setDownloadingId(file.id);
    try {
      const url = `${fileContentUrl(file.id)}?token=${encodeURIComponent(token)}`;
      if (Platform.OS === "web") {
        await Linking.openURL(url);
        return;
      }
      const download = await File.downloadFileAsync(
        url,
        new File(Paths.document, sanitizeFileName(file.name)),
        { idempotent: true }
      );
      Alert.alert("Downloaded", `Saved to ${download.uri}`);
    } catch (error) {
      Alert.alert(
        "Could not download document",
        error instanceof Error ? error.message : "Try again."
      );
    } finally {
      setDownloadingId(null);
    }
  }

  function startRename(
    target: { kind: "file"; file: BackedUpFile } | { kind: "folder"; folder: Folder }
  ) {
    setRenameTarget(target);
    setRenameName(target.kind === "file" ? target.file.name : target.folder.name);
  }

  async function saveRename() {
    const target = renameTarget;
    const name = renameName.trim();
    if (!target || !name) {
      return;
    }
    setRenaming(true);
    try {
      if (target.kind === "file") {
        await renameFile(token, target.file.id, name);
      } else {
        await renameFolder(token, target.folder.id, name);
      }
      setRenameTarget(null);
      await refresh();
    } catch (error) {
      Alert.alert(
        "Could not rename",
        error instanceof Error ? error.message : "Try again."
      );
    } finally {
      setRenaming(false);
    }
  }

  function renderDocumentRow(file: BackedUpFile) {
    const kind = documentKind(file);
    return (
      <View key={file.id} style={styles.docRowCompact}>
        <Pressable
          onPress={() => openDocument(file)}
          style={({ pressed }) => [styles.docMain, pressed && styles.pressed]}
        >
          <View style={styles.docTypeIcon}>
            <Ionicons name={kind.icon} color={theme.colors.primary} size={18} />
          </View>
          <View style={styles.userInfo}>
            <Text numberOfLines={1} style={styles.userName}>
              {file.name}
            </Text>
            <Text style={styles.userRole}>
              {kind.label} · {formatBytes(file.size)}
            </Text>
            <Text style={styles.docStatusLine}>
              {file.favorite ? "★ " : ""}✓ Backed up ·{" "}
              {new Date(file.createdAt).toLocaleDateString()}
            </Text>
          </View>
          <Pressable
            accessibilityLabel={file.favorite ? "Remove favorite" : "Favorite"}
            onPress={() => toggleFavorite(file)}
            style={({ pressed }) => [styles.docActionButton, pressed && styles.pressed]}
          >
            <Ionicons
              color={file.favorite ? theme.colors.warning : theme.colors.textFaint}
              name={file.favorite ? "star" : "star-outline"}
              size={17}
            />
          </Pressable>
          <Pressable
            accessibilityLabel="Download"
            disabled={downloadingId === file.id}
            onPress={() => downloadDocument(file)}
            style={({ pressed }) => [styles.docActionButton, pressed && styles.pressed]}
          >
            {downloadingId === file.id ? (
              <ActivityIndicator color={theme.colors.primary} size="small" />
            ) : (
              <Ionicons color={theme.colors.textFaint} name="download-outline" size={17} />
            )}
          </Pressable>
          <Pressable
            accessibilityLabel="Rename"
            onPress={() => startRename({ kind: "file", file })}
            style={({ pressed }) => [styles.docActionButton, pressed && styles.pressed]}
          >
            <Ionicons color={theme.colors.textFaint} name="pencil" size={17} />
          </Pressable>
          <Pressable
            accessibilityLabel="Delete"
            onPress={() => confirmDeleteDocument(file)}
            style={({ pressed }) => [styles.docActionButton, pressed && styles.pressed]}
          >
            <Ionicons color={theme.colors.danger} name="trash-outline" size={17} />
          </Pressable>
          <Pressable
            onPress={() => showDocumentMenu(file)}
            style={({ pressed }) => [styles.moreButton, pressed && styles.pressed]}
          >
            <Ionicons name="ellipsis-horizontal" color={theme.colors.textMuted} size={18} />
          </Pressable>
        </Pressable>
      </View>
    );
  }

  return (
    <View style={styles.galleryRoot}>
      <ScrollView
        contentContainerStyle={styles.galleryContent}
        refreshControl={
          <RefreshControl
            onRefresh={async () => {
              try {
                await refresh();
              } catch (error) {
                Alert.alert("Refresh failed", error instanceof Error ? error.message : "Try again.");
              }
            }}
            refreshing={loading}
            tintColor={theme.colors.primary}
          />
        }
        style={styles.galleryScroll}
      >
        <View style={styles.galleryHeader}>
          <View>
            <Text style={styles.adminTitle}>Documents</Text>
            <Text style={styles.gallerySubtitle}>
              {docCount} {docCount === 1 ? "document" : "documents"} · {folderCount}{" "}
              {folderCount === 1 ? "folder" : "folders"}
            </Text>
          </View>
          <View style={styles.headerActions}>
            <Pressable
              disabled={uploading}
              onPress={() => setImportSheetOpen(true)}
              style={({ pressed }) => [
                styles.primaryButton,
                styles.smallButton,
                styles.headerButton,
                pressed && styles.pressed,
                uploading && styles.disabled
              ]}
            >
              <Text style={styles.primaryText}>{uploading ? "Uploading..." : "Import"}</Text>
            </Pressable>
          </View>
        </View>

        <View style={styles.searchRow}>
          <View style={styles.searchBox}>
            <Ionicons name="search" color={theme.colors.textFaint} size={16} />
            <TextInput
              autoCapitalize="none"
              autoCorrect={false}
              onChangeText={setSearchQuery}
              placeholder="Search documents…"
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
            {DOC_FILTERS.map((item) => (
              <Pressable
                key={item.key}
                onPress={() => setDocFilter(item.key)}
                style={[styles.filterChip, docFilter === item.key && styles.filterChipActive]}
              >
                <Text
                  style={[
                    styles.filterChipText,
                    docFilter === item.key && styles.filterChipTextActive
                  ]}
                >
                  {item.label}
                </Text>
              </Pressable>
            ))}
          </ScrollView>
        </View>

        {stack.length > 0 ? (
          <Pressable
            onPress={() => setStack([])}
            style={({ pressed }) => [styles.breadcrumbBack, pressed && styles.pressed]}
          >
            <Ionicons name="arrow-back" color={theme.colors.primary} size={16} />
            <Text numberOfLines={1} style={styles.breadcrumbBackText}>
              Root{stack.map((item) => ` / ${item.name}`).join("")}
            </Text>
          </Pressable>
        ) : null}

        <View style={styles.timelineHeader}>
          <Text style={styles.timelineTitle}>
            FOLDERS{stack.length > 0 ? ` · ${stack[stack.length - 1].name.toUpperCase()}` : ""}
          </Text>
          <Text style={styles.timelineCount}>
            {childFolders.length + folderDocuments.length} items
          </Text>
        </View>
        {loading ? (
          <ActivityIndicator color={theme.colors.primary} style={styles.userLoading} />
        ) : childFolders.length === 0 && folderDocuments.length === 0 ? (
          <View style={styles.statusPanel}>
            <Text style={styles.panelTitle}>This folder is empty</Text>
            <Text style={styles.panelBody}>
              Use Import to back up documents here, or create a folder to organize them.
            </Text>
          </View>
        ) : (
          <View style={styles.docList}>
            {childFolders.map((folder) => renderFolderRow(folder))}
            {folderDocuments.map((file) => renderDocumentRow(file))}
          </View>
        )}

        <View style={styles.timelineHeader}>
          <Text style={styles.timelineTitle}>RECENT</Text>
          <Text style={styles.timelineCount}>{recentDocuments.length} documents</Text>
        </View>
        {loading ? (
          <ActivityIndicator color={theme.colors.primary} style={styles.userLoading} />
        ) : recentDocuments.length === 0 ? (
          <View style={styles.statusPanel}>
            <Text style={styles.panelTitle}>No documents yet</Text>
            <Text style={styles.panelBody}>
              No documents backed up yet. Tap Import to back up files from this device.
            </Text>
          </View>
        ) : (
          <View style={styles.docList}>
            {recentDocuments.map((file) => renderDocumentRow(file))}
          </View>
        )}
      </ScrollView>

      <Modal
        animationType="slide"
        onRequestClose={() => setFolderModal(false)}
        transparent
        visible={folderModal}
      >
        <KeyboardAvoidingView
          behavior={Platform.OS === "ios" ? "padding" : undefined}
          style={styles.modalOverlay}
        >
          <View style={styles.modalCard}>
            <Text style={styles.modalTitle}>
              New folder{currentFolderId !== null ? ` in ${stack[stack.length - 1].name}` : ""}
            </Text>
            <Text style={styles.label}>Folder name</Text>
            <TextInput
              autoFocus
              onChangeText={setFolderName}
              onSubmitEditing={createNewFolder}
              placeholder="e.g. Taxes 2026"
              placeholderTextColor={theme.colors.textFaint}
              style={styles.input}
              value={folderName}
            />
            <View style={styles.modalActions}>
              <Pressable
                disabled={creatingFolder}
                onPress={() => setFolderModal(false)}
                style={({ pressed }) => [
                  styles.secondaryButton,
                  styles.modalSecondary,
                  pressed && styles.pressed,
                  creatingFolder && styles.disabled
                ]}
              >
                <Text style={styles.secondaryText}>Cancel</Text>
              </Pressable>
              <Pressable
                disabled={creatingFolder || !folderName.trim()}
                onPress={createNewFolder}
                style={({ pressed }) => [
                  styles.primaryButton,
                  styles.modalPrimary,
                  pressed && styles.pressed,
                  (creatingFolder || !folderName.trim()) && styles.disabled
                ]}
              >
                <Text style={styles.primaryText}>
                  {creatingFolder ? "Creating..." : "Create Folder"}
                </Text>
              </Pressable>
            </View>
          </View>
        </KeyboardAvoidingView>
      </Modal>

      <Modal
        animationType="fade"
        onRequestClose={() => setImportSheetOpen(false)}
        transparent
        visible={importSheetOpen}
      >
        <View style={styles.sheetOverlay}>
          <Pressable onPress={() => setImportSheetOpen(false)} style={StyleSheet.absoluteFill} />
          <View style={styles.fabSheet}>
            <View style={styles.sheetHandle} />
            <Text style={styles.fabSheetTitle}>Import</Text>
            <Pressable
              onPress={() => {
                setImportSheetOpen(false);
                addDocuments();
              }}
              style={({ pressed }) => [styles.fabSheetAction, pressed && styles.pressed]}
            >
              <View style={styles.fabSheetIcon}>
                <Ionicons name="document-attach" color={theme.colors.primary} size={18} />
              </View>
              <Text style={styles.fabSheetActionText}>
                Import documents{currentFolderId !== null ? " here" : ""}
              </Text>
            </Pressable>
            <Pressable
              onPress={() => {
                setImportSheetOpen(false);
                setFolderModal(true);
              }}
              style={({ pressed }) => [styles.fabSheetAction, pressed && styles.pressed]}
            >
              <View style={styles.fabSheetIcon}>
                <Ionicons name="create" color={theme.colors.primary} size={18} />
              </View>
              <Text style={styles.fabSheetActionText}>Create folder</Text>
            </Pressable>
          </View>
        </View>
      </Modal>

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
            <Text style={styles.modalTitle}>
              Rename {renameTarget?.kind === "folder" ? "folder" : "document"}
            </Text>
            <Text style={styles.label}>New name</Text>
            <TextInput
              autoFocus
              onChangeText={setRenameName}
              onSubmitEditing={saveRename}
              placeholder="New name"
              placeholderTextColor={theme.colors.textFaint}
              style={styles.input}
              value={renameName}
            />
            <View style={styles.modalActions}>
              <Pressable
                disabled={renaming}
                onPress={() => setRenameTarget(null)}
                style={({ pressed }) => [
                  styles.secondaryButton,
                  styles.modalSecondary,
                  pressed && styles.pressed,
                  renaming && styles.disabled
                ]}
              >
                <Text style={styles.secondaryText}>Cancel</Text>
              </Pressable>
              <Pressable
                disabled={renaming || !renameName.trim()}
                onPress={saveRename}
                style={({ pressed }) => [
                  styles.primaryButton,
                  styles.modalPrimary,
                  pressed && styles.pressed,
                  (renaming || !renameName.trim()) && styles.disabled
                ]}
              >
                <Text style={styles.primaryText}>{renaming ? "Saving..." : "Save"}</Text>
              </Pressable>
            </View>
          </View>
        </KeyboardAvoidingView>
      </Modal>
    </View>
  );
}

// sanitizeFileName keeps a downloaded document's name safe to use as a cache
// file name on every platform.
function sanitizeFileName(name: string) {
  return name.replace(/[^a-zA-Z0-9._-]/g, "_");
}


function SettingsScreen({
  setTileMode,
  tileMode,
  token,
  user
}: {
  setTileMode: (mode: TileMode) => void;
  tileMode: TileMode;
  token: string;
  user: AuthUser;
}) {
  const { styles, theme } = useThemeStyles(createStyles);
  const { themeName, setThemeName } = useTheme();
  const [settings, setSettings] = useState<SyncSettings>(DEFAULT_SYNC_SETTINGS);
  const [savingSettings, setSavingSettings] = useState(false);
  const [lastSyncLabel, setLastSyncLabel] = useState<string | null>(null);
  const [storageUsed, setStorageUsed] = useState(0);
  const [storageLoading, setStorageLoading] = useState(true);

  useEffect(() => {
    loadSyncSettings()
      .then((saved) => {
        setSettings(saved);
        return getLastSyncStart();
      })
      .then((last) => {
        if (last) {
          setLastSyncLabel(new Date(last).toLocaleString());
        }
      })
      .catch((error) =>
        Alert.alert("Could not load settings", error instanceof Error ? error.message : "Try again.")
      );
  }, []);

  // Storage summary: the quota comes from the account, the used bytes from the
  // real file list so the card shows actual consumption.
  useEffect(() => {
    listFiles(token)
      .then((response) => {
        const files = response.files ?? [];
        setStorageUsed(files.reduce((sum, file) => sum + file.size, 0));
      })
      .catch(() => {
        // Storage stays 0 when the server is unreachable; the card hides the bar.
      })
      .finally(() => setStorageLoading(false));
  }, [token]);

  async function saveSettings() {
    setSavingSettings(true);
    try {
      await saveSyncSettings(settings);
      Alert.alert("Sync settings saved", "The schedule is applied while the app is open.");
    } catch (error) {
      Alert.alert("Could not save settings", error instanceof Error ? error.message : "Try again.");
    } finally {
      setSavingSettings(false);
    }
  }

  return (
    <View style={styles.galleryRoot}>
      <ScrollView contentContainerStyle={styles.galleryContent} style={styles.galleryScroll}>
        <View style={styles.galleryHeader}>
          <View>
            <Text style={styles.adminTitle}>Settings</Text>
            <Text style={styles.gallerySubtitle}>Signed in as {user.username}</Text>
          </View>
        </View>

        <View style={styles.statusPanel}>
          <View style={styles.settingsHeaderRow}>
            <View>
              <Text style={styles.panelTitle}>Account</Text>
              <Text style={styles.panelBody}>
                {user.username} · {user.isAdmin ? "Admin" : "Standard"}
              </Text>
            </View>
            <View style={styles.accountBadge}>
              <Ionicons
                color={user.isAdmin ? theme.colors.primary : theme.colors.success}
                name={user.isAdmin ? "shield-checkmark" : "person-circle"}
                size={14}
              />
              <Text style={styles.accountBadgeText}>{user.isAdmin ? "Admin" : "Standard"}</Text>
            </View>
          </View>
        </View>

        <View style={styles.statusPanel}>
          <View style={styles.settingsHeaderRow}>
            <View>
              <Text style={styles.panelTitle}>Storage</Text>
              <Text style={styles.panelBody}>
                {user.storageQuotaMB > 0 ? `${user.storageQuotaMB} MB quota` : "Unlimited quota"}
              </Text>
            </View>
            {!storageLoading ? (
              <Text style={styles.storagePercent}>
                {formatBytes(storageUsed)}
              </Text>
            ) : null}
          </View>
          {!storageLoading && user.storageQuotaMB > 0 ? (
            <View style={styles.storageBarTrack}>
              <View
                style={[
                  styles.storageBarFill,
                  {
                    width: `${Math.min(
                      (storageUsed / (user.storageQuotaMB * 1024 * 1024)) * 100,
                      100
                    )}%`
                  }
                ]}
              />
            </View>
          ) : null}
          <Text style={styles.storageCaption}>
            {formatBytes(storageUsed)} used{user.storageQuotaMB > 0
              ? ` of ${formatBytes(user.storageQuotaMB * 1024 * 1024)}`
              : " · unlimited quota"}
          </Text>
        </View>

        <View style={styles.statusPanel}>
          <Text style={styles.panelTitle}>Appearance</Text>
          <Text style={styles.panelBody}>
            Choose the BitBites theme. The Graphic theme is the default; your choice is saved on
            this device.
          </Text>
          <View style={styles.themeGrid}>
            {themeList.map((item) => {
              const active = themeName === item.name;
              return (
                <Pressable
                  accessibilityLabel={`${item.label} theme`}
                  accessibilityRole="button"
                  accessibilityState={{ selected: active }}
                  key={item.name}
                  onPress={() => setThemeName(item.name)}
                  style={({ pressed }) => [
                    styles.themeCard,
                    active && styles.themeCardActive,
                    pressed && styles.pressed
                  ]}
                >
                  <View style={[styles.themeSwatch, { backgroundColor: item.colors.background }]}>
                    <View style={[styles.themeSwatchCard, { backgroundColor: item.colors.card }]}>
                      <View
                        style={[
                          styles.themeSwatchAccent,
                          { backgroundColor: item.colors.primary }
                        ]}
                      />
                      <View style={[styles.themeSwatchLine, { backgroundColor: item.colors.text }]} />
                      <View
                        style={[styles.themeSwatchLine, styles.themeSwatchLineDim, { backgroundColor: item.colors.textMuted }]}
                      />
                    </View>
                  </View>
                  <View style={styles.themeCardRow}>
                    <View style={styles.themeCardText}>
                      <Text style={styles.themeCardName}>{item.label}</Text>
                      <Text numberOfLines={1} style={styles.themeCardDesc}>
                        {item.description}
                      </Text>
                    </View>
                    {active ? (
                      <Ionicons
                        color={theme.colors.primary}
                        name="checkmark-circle"
                        size={18}
                      />
                    ) : null}
                  </View>
                </Pressable>
              );
            })}
          </View>
        </View>

        <View style={styles.statusPanel}>
          <Text style={styles.panelTitle}>Gallery</Text>
          <Text style={styles.panelBody}>
            Tiles can be a uniform grid or a random mix of long, big and small tiles. Either way,
            pinch the grid in the Gallery to resize them.
          </Text>
          <View style={styles.switchRow}>
            <View style={styles.switchLabelWrap}>
              <Text style={styles.switchLabel}>Random tile sizes</Text>
              <Text style={styles.switchHint}>
                Mix long, big and small tiles instead of a uniform grid
              </Text>
            </View>
            <Switch
              onValueChange={(enabled) => setTileMode(enabled ? "random" : "normal")}
              thumbColor={tileMode === "random" ? theme.colors.primary : theme.colors.switchOff}
              trackColor={{ false: theme.colors.switchOff, true: theme.colors.switchOn }}
              value={tileMode === "random"}
            />
          </View>
        </View>

        <View style={styles.statusPanel}>
          <Text style={styles.panelTitle}>System</Text>
          <Text style={styles.panelBody}>
            Automatic sync backs up not-yet-backed-up photos on a schedule while the app is open.
          </Text>
          <View style={styles.switchRow}>
            <View style={styles.switchLabelWrap}>
              <Text style={styles.switchLabel}>Automatic sync</Text>
              <Text style={styles.switchHint}>
                Back up new photos automatically
              </Text>
            </View>
            <Switch
              onValueChange={(enabled) => setSettings((prev) => ({ ...prev, enabled }))}
              thumbColor={settings.enabled ? theme.colors.primary : theme.colors.switchOff}
              trackColor={{ false: theme.colors.switchOff, true: theme.colors.switchOn }}
              value={settings.enabled}
            />
          </View>
          {settings.enabled ? (
            <>
              <View style={styles.syncRow}>
                <View style={styles.syncField}>
                  <Text style={styles.label}>Start every (min)</Text>
                  <TextInput
                    keyboardType="number-pad"
                    onChangeText={(text) =>
                      setSettings((prev) => ({
                        ...prev,
                        intervalMinutes: Math.max(1, parseInt(text, 10) || 1)
                      }))
                    }
                    style={styles.input}
                    value={String(settings.intervalMinutes)}
                  />
                </View>
                <View style={styles.syncField}>
                  <Text style={styles.label}>Run for (min)</Text>
                  <TextInput
                    keyboardType="number-pad"
                    onChangeText={(text) =>
                      setSettings((prev) => ({
                        ...prev,
                        durationMinutes: Math.max(1, parseInt(text, 10) || 1)
                      }))
                    }
                    style={styles.input}
                    value={String(settings.durationMinutes)}
                  />
                </View>
              </View>
              <Pressable
                disabled={savingSettings}
                onPress={saveSettings}
                style={({ pressed }) => [styles.primaryButton, pressed && styles.pressed, savingSettings && styles.disabled]}
              >
                <Text style={styles.primaryText}>{savingSettings ? "Saving..." : "Save Schedule"}</Text>
              </Pressable>
            </>
          ) : null}
          {lastSyncLabel ? <Text style={styles.hintText}>Last sync started: {lastSyncLabel}</Text> : null}
        </View>
      </ScrollView>
    </View>
  );
}

function AdminScreen({
  token,
  currentUser
}: {
  token: string;
  currentUser: AuthUser;
}) {
  const { styles, theme } = useThemeStyles(createStyles);
  const [users, setUsers] = useState<AuthUser[]>([]);
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [loading, setLoading] = useState(true);
  const [creating, setCreating] = useState(false);
  const [deletingId, setDeletingId] = useState<number | null>(null);
  const [editing, setEditing] = useState<AuthUser | null>(null);
  const [editUsername, setEditUsername] = useState("");
  const [editPassword, setEditPassword] = useState("");
  const [editIsAdmin, setEditIsAdmin] = useState(false);
  const [editQuota, setEditQuota] = useState("");
  const [saving, setSaving] = useState(false);
  const [resetting, setResetting] = useState(false);
  const [drives, setDrives] = useState<DrivesResult | null>(null);
  const [drivesLoading, setDrivesLoading] = useState(true);
  const [savingMode, setSavingMode] = useState(false);
  const [userUsage, setUserUsage] = useState<Record<number, number>>({});
  const [totalStorage, setTotalStorage] = useState(0);

  async function refresh() {
    const response = await listUsers(token);
    setUsers(response.users);
  }

  // Per-user usage powers the storage bars next to each account: every file
  // carries its owner's userId, so a single listFiles call is enough.
  async function loadUsage() {
    const response = await listFiles(token);
    const usage: Record<number, number> = {};
    let total = 0;
    for (const file of response.files ?? []) {
      usage[file.userId] = (usage[file.userId] ?? 0) + file.size;
      total += file.size;
    }
    setUserUsage(usage);
    setTotalStorage(total);
  }

  useEffect(() => {
    refresh()
      .catch((error) =>
        Alert.alert("Could not load users", error instanceof Error ? error.message : "Try again.")
      )
      .finally(() => setLoading(false));
    getDrives(token)
      .then(setDrives)
      .catch((error) =>
        Alert.alert("Could not load storage", error instanceof Error ? error.message : "Try again.")
      )
      .finally(() => setDrivesLoading(false));
    loadUsage().catch(() => {
      // Usage stays empty when the file list is unavailable; bars just hide.
    });
  }, [token]);

  // Changing storage mode can affect how existing files are laid out, so it
  // always requires an explicit confirmation first.
  function confirmChangeMode(mode: string) {
    const isMirror = mode === "mirror";
    Alert.alert(
      isMirror ? "Switch to Mirror?" : "Switch to Independent?",
      isMirror
        ? "Mirror (RAID 1) duplicates every file onto each drive for redundancy, but uses more capacity. Existing files are re-laid out by the background worker."
        : "Independent (JBOD) spreads files across drives for maximum capacity, but offers no redundancy if a drive fails.",
      [
        { text: "Cancel", style: "cancel" },
        { text: "Switch", onPress: () => changeMode(mode) }
      ]
    );
  }

  async function changeMode(mode: string) {
    setSavingMode(true);
    try {
      setDrives(await setDriveMode(token, mode));
    } catch (error) {
      Alert.alert(
        "Could not change storage mode",
        error instanceof Error ? error.message : "Try again."
      );
    } finally {
      setSavingMode(false);
    }
  }

  async function createUser() {
    if (!username.trim() || !password) {
      return;
    }
    setCreating(true);
    try {
      await register(username.trim(), password, token);
      setUsername("");
      setPassword("");
      await refresh();
    } catch (error) {
      Alert.alert("Could not create user", error instanceof Error ? error.message : "Try again.");
    } finally {
      setCreating(false);
    }
  }

  // showUserMenu keeps destructive actions out of the row: Delete and Reset
  // data live behind the overflow menu so an accidental tap is unlikely.
  function showUserMenu(user: AuthUser) {
    Alert.alert(user.username, undefined, [
      { text: "Edit", onPress: () => openEdit(user) },
      { text: "Reset data", onPress: () => confirmResetData(user) },
      {
        text: "Delete",
        style: "destructive",
        onPress: () => confirmDelete(user)
      },
      { text: "Cancel", style: "cancel" }
    ]);
  }

  function confirmDelete(user: AuthUser) {
    Alert.alert("Delete user", `Delete "${user.username}"? Their account and sessions will be removed.`, [
      { text: "Cancel", style: "cancel" },
      { text: "Delete", style: "destructive", onPress: () => removeUser(user) }
    ]);
  }

  async function removeUser(user: AuthUser) {
    setDeletingId(user.id);
    try {
      await deleteUser(token, user.id);
      await refresh();
    } catch (error) {
      Alert.alert("Could not delete user", error instanceof Error ? error.message : "Try again.");
    } finally {
      setDeletingId(null);
    }
  }

  function openEdit(user: AuthUser) {
    setEditing(user);
    setEditUsername(user.username);
    setEditPassword("");
    setEditIsAdmin(user.isAdmin);
    setEditQuota(user.storageQuotaMB > 0 ? String(user.storageQuotaMB) : "");
  }

  async function saveEdit() {
    if (!editing) {
      return;
    }
    setSaving(true);
    try {
      const updates: {
        username?: string;
        password?: string;
        isAdmin?: boolean;
        storageQuotaMB?: number;
      } = {};
      const newUsername = editUsername.trim();
      if (newUsername && newUsername !== editing.username) {
        updates.username = newUsername;
      }
      if (editPassword) {
        updates.password = editPassword;
      }
      if (editing.id !== currentUser.id && editIsAdmin !== editing.isAdmin) {
        updates.isAdmin = editIsAdmin;
      }
      const quota = parseInt(editQuota, 10);
      if (
        editQuota.trim() !== "" &&
        !Number.isNaN(quota) &&
        quota >= 0 &&
        quota !== editing.storageQuotaMB
      ) {
        updates.storageQuotaMB = quota;
      }
      if (Object.keys(updates).length > 0) {
        await updateUser(token, editing.id, updates);
        await refresh();
      }
      setEditing(null);
    } catch (error) {
      Alert.alert("Could not update user", error instanceof Error ? error.message : "Try again.");
    } finally {
      setSaving(false);
    }
  }

  function confirmResetData(user: AuthUser) {
    Alert.alert(
      "Reset data",
      `Clear all backed-up data for "${user.username}"? This cannot be undone.`,
      [
        { text: "Cancel", style: "cancel" },
        { text: "Reset", style: "destructive", onPress: () => resetData(user) }
      ]
    );
  }

  async function resetData(user: AuthUser) {
    setResetting(true);
    try {
      const result = await resetUserData(token, user.id);
      Alert.alert("Data reset", result.message);
    } catch (error) {
      Alert.alert("Could not reset data", error instanceof Error ? error.message : "Try again.");
    } finally {
      setResetting(false);
    }
  }

  return (
    <KeyboardAvoidingView
      behavior={Platform.OS === "ios" ? "padding" : undefined}
      style={styles.adminWrap}
    >
      <View style={styles.adminHeader}>
        <Text style={styles.adminTitle}>Admin</Text>
        <Text style={styles.subtitle}>Signed in as {currentUser.username}</Text>
      </View>

      <ScrollView style={styles.adminScroll} contentContainerStyle={styles.adminScrollContent}>
        <View style={styles.adminSummary}>
          <View style={styles.adminSummaryStat}>
            <Text style={styles.adminSummaryValue}>{users.length}</Text>
            <Text style={styles.adminSummaryLabel}>Users</Text>
          </View>
          <View style={styles.adminSummaryStat}>
            <Text style={styles.adminSummaryValue}>{formatBytes(totalStorage)}</Text>
            <Text style={styles.adminSummaryLabel}>Stored</Text>
          </View>
          <View style={styles.adminSummaryStat}>
            <Text style={styles.adminSummaryValue}>
              {drives ? `${drives.drives.filter((d) => d.online).length}/${drives.drives.length}` : "—"}
            </Text>
            <Text style={styles.adminSummaryLabel}>Drives online</Text>
          </View>
        </View>

        <View style={styles.statusPanel}>
          <Text style={styles.panelTitle}>Storage / RAID</Text>
          <Text style={styles.panelBody}>
            Choose how uploads use the storage drives. Mirror writes every file to every drive
            (redundant, like RAID 1); Independent spreads files across drives for capacity (like
            JBOD).
          </Text>
          {drivesLoading ? (
            <ActivityIndicator color={theme.colors.primary} style={styles.userLoading} />
          ) : drives ? (
            <>
              <View style={styles.modeRow}>
                {(["mirror", "independent"] as const).map((mode) => {
                  const active = drives.mode === mode;
                  return (
                    <Pressable
                      disabled={savingMode || active}
                      key={mode}
                      onPress={() => confirmChangeMode(mode)}
                      style={({ pressed }) => [
                        styles.modeButton,
                        active && styles.modeButtonActive,
                        pressed && styles.pressed,
                        (savingMode || active) && styles.disabled
                      ]}
                    >
                      <Text style={[styles.modeButtonText, active && styles.modeButtonTextActive]}>
                        {mode === "mirror" ? "Mirror" : "Independent"}
                      </Text>
                    </Pressable>
                  );
                })}
              </View>
              <View style={styles.raidExplain}>
                <Text style={styles.raidExplainTitle}>
                  {drives.mode === "mirror" ? "Mirror" : "Independent"}
                </Text>
                {drives.mode === "mirror" ? (
                  <>
                    <Text style={styles.raidExplainLine}>
                      ✓ Data duplicated across every drive — better redundancy
                    </Text>
                    <Text style={styles.raidExplainLine}>
                      − Less usable capacity
                    </Text>
                  </>
                ) : (
                  <>
                    <Text style={styles.raidExplainLine}>
                      ✓ Drives used separately — maximum capacity
                    </Text>
                    <Text style={styles.raidExplainLine}>
                      − No redundancy if a drive fails
                    </Text>
                  </>
                )}
              </View>
              <Text style={styles.raidWarning}>
                ⚠ Changing storage mode may affect how existing files are stored. A confirmation is
                required before the change is applied.
              </Text>
              {drives.drives.map((drive) => (
                <View key={drive.id} style={styles.driveRow}>
                  <View style={styles.userInfo}>
                    <Text style={styles.userName}>Drive {drive.id}</Text>
                    <Text numberOfLines={1} style={styles.userRole}>{drive.path}</Text>
                  </View>
                  <View
                    style={[
                      styles.driveStatus,
                      drive.online ? styles.driveOnline : styles.driveOffline
                    ]}
                  >
                    <Text
                      style={[
                        styles.driveStatusText,
                        drive.online
                          ? styles.driveStatusTextOnline
                          : styles.driveStatusTextOffline
                      ]}
                    >
                      {drive.online ? "Online" : "Offline"}
                    </Text>
                  </View>
                </View>
              ))}
            </>
          ) : null}
        </View>

        <View style={styles.statusPanel}>
          <Text style={styles.panelTitle}>Users ({users.length})</Text>
          {loading ? (
            <ActivityIndicator color={theme.colors.primary} style={styles.userLoading} />
          ) : users.length === 0 ? (
            <Text style={styles.panelBody}>No users yet.</Text>
          ) : (
            users.map((user) => {
              const used = userUsage[user.id] ?? 0;
              const quota = user.storageQuotaMB > 0 ? user.storageQuotaMB * 1024 * 1024 : 0;
              const usedFraction = quota > 0 ? Math.min(used / quota, 1) : 0;
              const isSelf = user.id === currentUser.id;
              return (
                <View key={user.id} style={styles.userRow}>
                  <View style={styles.userInfo}>
                    <View style={styles.userNameRow}>
                      <Text style={styles.userName}>{user.username}</Text>
                      {isSelf ? (
                        <View style={styles.youBadge}>
                          <Text style={styles.youBadgeText}>YOU</Text>
                        </View>
                      ) : null}
                    </View>
                    <Text style={styles.userRole}>
                      {user.isAdmin ? "Admin" : "Standard"} ·{" "}
                      {quota > 0 ? `${formatBytes(quota)} quota` : "Unlimited"}
                    </Text>
                    {quota > 0 ? (
                      <View style={styles.userUsageRow}>
                        <View style={styles.userUsageTrack}>
                          <View
                            style={[
                              styles.userUsageFill,
                              { width: `${Math.max(usedFraction * 100, used > 0 ? 2 : 0)}%` }
                            ]}
                          />
                        </View>
                        <Text style={styles.userUsageText}>
                          {formatBytes(used)} / {formatBytes(quota)}
                        </Text>
                      </View>
                    ) : used > 0 ? (
                      <Text style={styles.userUsageText}>{formatBytes(used)} used</Text>
                    ) : null}
                  </View>
                  <View style={styles.userActions}>
                    <Pressable
                      onPress={() => openEdit(user)}
                      style={({ pressed }) => [styles.editButton, pressed && styles.pressed]}
                    >
                      <Text style={styles.editText}>Edit</Text>
                    </Pressable>
                    <Pressable
                      accessibilityLabel={`More actions for ${user.username}`}
                      onPress={() => showUserMenu(user)}
                      style={({ pressed }) => [styles.moreButton, pressed && styles.pressed]}
                    >
                      <Ionicons name="ellipsis-horizontal" color={theme.colors.textMuted} size={18} />
                    </Pressable>
                  </View>
                </View>
              );
            })
          )}
        </View>

        <View style={styles.statusPanel}>
          <Text style={styles.panelTitle}>Create user</Text>
          <Text style={styles.panelBody}>Add a non-admin account that can sign in to this backup device.</Text>

          <Text style={styles.label}>Username</Text>
          <TextInput
            autoCapitalize="none"
            autoCorrect={false}
            onChangeText={setUsername}
            placeholder="e.g. priya"
            style={styles.input}
            value={username}
          />

          <Text style={styles.label}>Password</Text>
          <TextInput
            onChangeText={setPassword}
            placeholder="At least 8 characters"
            secureTextEntry
            style={styles.input}
            value={password}
          />

          <Pressable
            disabled={creating}
            onPress={createUser}
            style={({ pressed }) => [styles.primaryButton, pressed && styles.pressed, creating && styles.disabled]}
          >
            <Text style={styles.primaryText}>{creating ? "Creating..." : "Create User"}</Text>
          </Pressable>
        </View>
      </ScrollView>

      <Modal
        animationType="slide"
        onRequestClose={() => setEditing(null)}
        transparent
        visible={editing !== null}
      >
        <KeyboardAvoidingView
          behavior={Platform.OS === "ios" ? "padding" : undefined}
          style={styles.modalOverlay}
        >
          <View style={styles.modalCard}>
            <Text style={styles.modalTitle}>Edit {editing?.username}</Text>

            <Text style={styles.label}>Username</Text>
            <TextInput
              autoCapitalize="none"
              autoCorrect={false}
              onChangeText={setEditUsername}
              placeholder="Username"
              placeholderTextColor={theme.colors.textFaint}
              style={styles.input}
              value={editUsername}
            />

            <Text style={styles.label}>New password (leave blank to keep current)</Text>
            <TextInput
              onChangeText={setEditPassword}
              placeholder="At least 8 characters"
              placeholderTextColor={theme.colors.textFaint}
              secureTextEntry
              style={styles.input}
              value={editPassword}
            />

            <View style={styles.switchRow}>
              <Text style={styles.switchLabel}>Admin role</Text>
              <Switch
                disabled={editing?.id === currentUser.id}
                onValueChange={setEditIsAdmin}
                thumbColor={editIsAdmin ? theme.colors.primary : theme.colors.switchOff}
                trackColor={{ false: theme.colors.switchOff, true: theme.colors.switchOn }}
                value={editIsAdmin}
              />
            </View>
            {editing?.id === currentUser.id ? (
              <Text style={styles.hintText}>You cannot change your own admin role.</Text>
            ) : null}

            <Text style={styles.label}>Storage quota (MB — 0 or blank = unlimited)</Text>
            <TextInput
              keyboardType="number-pad"
              onChangeText={setEditQuota}
              placeholder="e.g. 1024"
              placeholderTextColor={theme.colors.textFaint}
              style={styles.input}
              value={editQuota}
            />

            <View style={styles.modalActions}>
              <Pressable
                disabled={saving || resetting}
                onPress={() => setEditing(null)}
                style={({ pressed }) => [
                  styles.secondaryButton,
                  styles.modalSecondary,
                  pressed && styles.pressed,
                  (saving || resetting) && styles.disabled
                ]}
              >
                <Text style={styles.secondaryText}>Cancel</Text>
              </Pressable>
              <Pressable
                disabled={saving || resetting}
                onPress={saveEdit}
                style={({ pressed }) => [
                  styles.primaryButton,
                  styles.modalPrimary,
                  pressed && styles.pressed,
                  (saving || resetting) && styles.disabled
                ]}
              >
                <Text style={styles.primaryText}>{saving ? "Saving..." : "Save Changes"}</Text>
              </Pressable>
            </View>

            <Pressable
              disabled={saving || resetting}
              onPress={() => editing && confirmResetData(editing)}
              style={({ pressed }) => [
                styles.dangerButton,
                pressed && styles.pressed,
                (saving || resetting) && styles.disabled
              ]}
            >
              <Text style={styles.dangerText}>{resetting ? "Resetting..." : "Reset User Data"}</Text>
            </Pressable>
          </View>
        </KeyboardAvoidingView>
      </Modal>
    </KeyboardAvoidingView>
  );
}

const createStyles = (theme: Theme) => {
  return StyleSheet.create({
  safeArea: {
    flex: 1,
    backgroundColor: theme.colors.background
  },
  center: {
    flex: 1,
    alignItems: "center",
    justifyContent: "center"
  },
  authWrap: {
    flex: 1,
    paddingHorizontal: 24
  },
  authScroll: {
    flexGrow: 1,
    justifyContent: "center"
  },
  brandBlock: {
    alignItems: "center",
    marginBottom: 32
  },
  logoBadge: {
    alignItems: "center",
    backgroundColor: theme.colors.primary,
    borderRadius: 24,
    elevation: 4,
    height: 72,
    justifyContent: "center",
    marginBottom: 18,
    overflow: "hidden",
    shadowColor: theme.colors.primary,
    shadowOffset: { width: 0, height: 4 },
    shadowOpacity: 0.3,
    shadowRadius: 8,
    width: 72,
    zIndex: 2
  },
  logoBadgeAccent: {
    backgroundColor: theme.colors.secondary,
    borderRadius: 18,
    bottom: -12,
    height: 36,
    opacity: 0.55,
    position: "absolute",
    right: -12,
    width: 36
  },
  authDecorRing: {
    alignSelf: "center",
    borderColor: theme.colors.primaryGlow,
    borderRadius: 100,
    borderWidth: 1,
    height: 200,
    position: "absolute",
    top: 8,
    width: 200
  },
  authDecorRingSmall: {
    alignSelf: "center",
    borderColor: theme.colors.primaryGlow,
    borderRadius: 70,
    borderWidth: 1,
    height: 140,
    position: "absolute",
    top: 38,
    width: 140
  },
  logoText: {
    color: theme.colors.onAccent,
    fontSize: 28,
    fontWeight: "900",
    letterSpacing: 1
  },
  brand: {
    color: theme.colors.text,
    fontSize: 38,
    fontWeight: "800",
    letterSpacing: 0
  },
  subtitle: {
    color: theme.colors.textSecondary,
    fontSize: 16,
    lineHeight: 24,
    marginTop: 8,
    textAlign: "center"
  },
  formCard: {
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: 20,
    borderWidth: 1,
    elevation: 2,
    gap: 12,
    padding: 20,
    shadowColor: theme.colors.scrim,
    shadowOffset: { width: 0, height: 6 },
    shadowOpacity: 0.08,
    shadowRadius: 16
  },
  passwordRow: {
    flexDirection: "row",
    gap: 8
  },
  passwordInput: {
    flex: 1
  },
  eyeButton: {
    alignItems: "center",
    borderColor: theme.colors.borderStrong,
    borderRadius: 10,
    borderWidth: 1,
    justifyContent: "center",
    minHeight: 52,
    paddingHorizontal: 14
  },
  eyeText: {
    color: theme.colors.primary,
    fontSize: 14,
    fontWeight: "800"
  },
  label: {
    color: theme.colors.textSecondary,
    fontSize: 14,
    fontWeight: "700"
  },
  input: {
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.borderStrong,
    borderRadius: 10,
    borderWidth: 1,
    color: theme.colors.text,
    fontSize: 16,
    minHeight: 52,
    paddingHorizontal: 14
  },
  primaryButton: {
    alignItems: "center",
    backgroundColor: theme.colors.primary,
    borderRadius: 14,
    elevation: 3,
    minHeight: 52,
    justifyContent: "center",
    marginTop: 8,
    shadowColor: theme.colors.primary,
    shadowOffset: { width: 0, height: 4 },
    shadowOpacity: 0.25,
    shadowRadius: 8
  },
  primaryText: {
    color: theme.colors.onAccent,
    fontSize: 16,
    fontWeight: "800"
  },
  linkButton: {
    alignItems: "center",
    paddingVertical: 12
  },
  linkText: {
    color: theme.colors.primary,
    fontSize: 15,
    fontWeight: "700"
  },
  home: {
    flex: 1,
    justifyContent: "space-between",
    padding: 24
  },
  homeActions: {
    gap: 12
  },
  placeholderWrap: {
    flex: 1,
    padding: 24,
    paddingTop: 16
  },
  galleryRoot: {
    flex: 1
  },
  galleryScroll: {
    flex: 1
  },
  galleryContent: {
    gap: 16,
    paddingBottom: 116,
    paddingHorizontal: 24,
    paddingTop: 16
  },
  galleryHeader: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between"
  },
  galleryHeaderColumn: {
    flex: 1,
    gap: 10
  },
  galleryCount: {
    color: theme.colors.textSecondary,
    fontSize: 14,
    fontWeight: "600"
  },
  galleryTabRow: {
    alignItems: "center",
    flexDirection: "row",
    width: "100%"
  },
  galleryTabSide: {
    alignItems: "flex-start",
    flex: 1
  },
  galleryTabSideRight: {
    alignItems: "flex-end"
  },
  gallerySubtitle: {
    color: theme.colors.textSecondary,
    fontSize: 14,
    marginTop: 2
  },
  backupStatusBadge: {
    alignItems: "center",
    borderRadius: 16,
    flexDirection: "row",
    gap: 4,
    padding: 6
  },
  backupStatusCount: {
    color: theme.colors.warning,
    fontSize: 13,
    fontWeight: "800"
  },
  tabShell: {
    flex: 1
  },
  miniPlayerWrap: {
    left: 12,
    position: "absolute",
    right: 12,
    zIndex: 20
  },
  miniPlayer: {
    alignItems: "center",
    backgroundColor: "#12221A",
    borderRadius: 16,
    elevation: 8,
    flexDirection: "row",
    gap: 10,
    paddingHorizontal: 12,
    paddingVertical: 9,
    shadowColor: "#000000",
    shadowOffset: { width: 0, height: 6 },
    shadowOpacity: 0.25,
    shadowRadius: 12
  },
  miniPlayerArt: {
    alignItems: "center",
    backgroundColor: "rgba(255, 255, 255, 0.12)",
    borderRadius: 10,
    height: 38,
    justifyContent: "center",
    width: 38
  },
  miniPlayerInfo: {
    flex: 1
  },
  miniPlayerTitle: {
    color: "#FFFFFF",
    fontSize: 13,
    fontWeight: "700"
  },
  miniPlayerSub: {
    color: "#ADBBB4",
    fontSize: 11,
    marginTop: 2
  },
  miniPlayerButton: {
    alignItems: "center",
    height: 36,
    justifyContent: "center",
    width: 36
  },
  dashGreeting: {
    marginBottom: 14,
    marginTop: 4
  },
  dashGreetingName: {
    color: theme.colors.text,
    fontSize: 26,
    fontWeight: "900",
    letterSpacing: -0.5
  },
  dashGreetingSub: {
    color: theme.colors.textMuted,
    fontSize: 13,
    marginTop: 4
  },
  heroCard: {
    backgroundColor: theme.gradient.start,
    borderRadius: theme.radius.xl,
    elevation: 6,
    height: 252,
    overflow: "hidden",
    position: "relative",
    shadowColor: theme.colors.primary,
    shadowOffset: { width: 0, height: 12 },
    shadowOpacity: 0.3,
    shadowRadius: 20
  },
  heroGlow: {
    backgroundColor: theme.colors.secondary,
    borderRadius: 150,
    height: 300,
    opacity: 0.16,
    position: "absolute",
    right: -130,
    top: -110,
    width: 300
  },
  heroRing: {
    borderColor: "rgba(255, 255, 255, 0.18)",
    borderRadius: 145,
    borderWidth: 1,
    height: 290,
    position: "absolute",
    right: -120,
    top: -100,
    width: 290
  },
  heroRingSmall: {
    backgroundColor: "rgba(255, 255, 255, 0.05)",
    borderColor: "rgba(255, 255, 255, 0.14)",
    borderRadius: 100,
    borderWidth: 1,
    bottom: -70,
    height: 200,
    position: "absolute",
    right: -50,
    width: 200
  },
  heroContent: {
    padding: 18,
    position: "relative",
    zIndex: 3
  },
  heroStatusPill: {
    alignItems: "center",
    alignSelf: "flex-start",
    backgroundColor: "rgba(255, 255, 255, 0.12)",
    borderColor: "rgba(255, 255, 255, 0.3)",
    borderRadius: theme.radius.pill,
    borderWidth: 1,
    flexDirection: "row",
    gap: 6,
    paddingHorizontal: 10,
    paddingVertical: 6
  },
  heroStatusDot: {
    backgroundColor: "#52F39E",
    borderRadius: 4,
    height: 7,
    shadowColor: "#52F39E",
    shadowOpacity: 0.9,
    shadowRadius: 6,
    width: 7
  },
  heroStatusText: {
    color: "#FFFFFF",
    fontSize: 10,
    fontWeight: "900",
    letterSpacing: 0.6
  },
  heroTitle: {
    color: "#FFFFFF",
    fontSize: 27,
    fontWeight: "900",
    letterSpacing: -0.5,
    lineHeight: 30,
    marginTop: 16
  },
  heroBody: {
    color: "#D5EEE4",
    fontSize: 12,
    lineHeight: 17,
    marginTop: 6,
    maxWidth: 230
  },
  heroButton: {
    alignItems: "center",
    alignSelf: "flex-start",
    backgroundColor: theme.colors.card,
    borderRadius: theme.radius.md,
    elevation: 3,
    marginTop: 14,
    paddingHorizontal: 16,
    paddingVertical: 11,
    shadowColor: "#003D28",
    shadowOffset: { width: 0, height: 6 },
    shadowOpacity: 0.35,
    shadowRadius: 10
  },
  heroButtonText: {
    color: theme.colors.primary,
    fontSize: 13,
    fontWeight: "900"
  },
  heroDevice: {
    backgroundColor: "#0B100D",
    borderRadius: 18,
    bottom: 18,
    height: 88,
    paddingLeft: 14,
    paddingTop: 15,
    position: "absolute",
    right: 16,
    transform: [{ rotate: "-8deg" }],
    width: 132
  },
  heroDeviceLabel: {
    color: "#738078",
    fontSize: 7,
    fontWeight: "800",
    letterSpacing: 1.5
  },
  heroDeviceLine: {
    backgroundColor: "#26302B",
    borderRadius: 4,
    bottom: 15,
    height: 3,
    left: 14,
    overflow: "hidden",
    position: "absolute",
    right: 38
  },
  heroDeviceFill: {
    backgroundColor: theme.colors.secondary,
    height: "100%",
    width: "58%"
  },
  heroDeviceDot: {
    backgroundColor: theme.colors.secondary,
    borderRadius: 4,
    bottom: 14,
    height: 8,
    position: "absolute",
    right: 15,
    shadowColor: "#39EE92",
    shadowOpacity: 0.9,
    shadowRadius: 7,
    width: 8
  },
  heroWave: {
    alignItems: "flex-end",
    bottom: 8,
    flexDirection: "row",
    gap: 3,
    left: 18,
    opacity: 0.55,
    position: "absolute",
    width: 125
  },
  heroWaveBar: {
    backgroundColor: theme.gradient.end,
    borderRadius: 8,
    width: 4
  },
  metricsRow: {
    flexDirection: "row",
    gap: 10,
    marginTop: 10
  },
  metricCard: {
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: theme.radius.lg,
    borderWidth: 1,
    elevation: 2,
    flex: 1,
    padding: 14,
    shadowColor: theme.colors.scrim,
    shadowOffset: { width: 0, height: 6 },
    shadowOpacity: 0.06,
    shadowRadius: 14
  },
  metricCardStorage: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between"
  },
  metricTitleRow: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between"
  },
  metricTitle: {
    color: theme.colors.textMuted,
    fontSize: 10,
    fontWeight: "800",
    letterSpacing: 0.4
  },
  metricLive: {
    color: theme.colors.success,
    fontSize: 10,
    fontWeight: "900"
  },
  metricValue: {
    color: theme.colors.text,
    fontSize: 25,
    fontWeight: "900",
    marginTop: 4
  },
  metricSub: {
    color: theme.colors.textMuted,
    fontSize: 10,
    marginTop: 2
  },
  tinyBar: {
    backgroundColor: theme.colors.track,
    borderRadius: theme.radius.pill,
    height: 6,
    marginTop: 8,
    overflow: "hidden"
  },
  tinyBarFill: {
    backgroundColor: theme.colors.primary,
    borderRadius: theme.radius.pill,
    height: "100%"
  },
  ring: {
    borderColor: theme.colors.primary,
    borderRadius: 28,
    borderWidth: 6,
    height: 56,
    position: "relative",
    width: 56
  },
  ringInner: {
    alignItems: "center",
    backgroundColor: theme.colors.card,
    borderRadius: 22,
    height: 44,
    justifyContent: "center",
    left: 0,
    position: "absolute",
    top: 0,
    width: 44
  },
  ringText: {
    color: theme.colors.text,
    fontSize: 11,
    fontWeight: "900"
  },
  quickRow: {
    flexDirection: "row",
    gap: 8,
    marginTop: 10
  },
  quickCard: {
    alignItems: "center",
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: theme.radius.lg,
    borderWidth: 1,
    elevation: 2,
    flex: 1,
    paddingVertical: 10,
    shadowColor: theme.colors.scrim,
    shadowOffset: { width: 0, height: 5 },
    shadowOpacity: 0.05,
    shadowRadius: 12
  },
  quickIcon: {
    alignItems: "center",
    backgroundColor: theme.colors.primarySoft,
    borderRadius: 12,
    height: 34,
    justifyContent: "center",
    marginBottom: 5,
    width: 34
  },
  quickLabel: {
    color: theme.colors.text,
    fontSize: 9,
    fontWeight: "900"
  },
  dashSection: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between",
    marginBottom: 9,
    marginTop: 18
  },
  dashSectionTitle: {
    color: theme.colors.text,
    fontSize: 14,
    fontWeight: "800"
  },
  dashSectionLink: {
    color: theme.colors.primary,
    fontSize: 11,
    fontWeight: "900"
  },
  activityCard: {
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: theme.radius.lg,
    borderWidth: 1,
    elevation: 2,
    paddingHorizontal: 13,
    paddingVertical: 4,
    shadowColor: theme.colors.scrim,
    shadowOffset: { width: 0, height: 5 },
    shadowOpacity: 0.05,
    shadowRadius: 12
  },
  activityRow: {
    alignItems: "center",
    borderBottomColor: theme.colors.divider,
    borderBottomWidth: 1,
    flexDirection: "row",
    gap: 9,
    paddingVertical: 11
  },
  activityRowLast: {
    borderBottomWidth: 0
  },
  activityIcon: {
    alignItems: "center",
    backgroundColor: theme.colors.primarySoft,
    borderRadius: 11,
    height: 33,
    justifyContent: "center",
    width: 33
  },
  activityTextWrap: {
    flex: 1
  },
  activityTitle: {
    color: theme.colors.text,
    fontSize: 12,
    fontWeight: "700"
  },
  activitySub: {
    color: theme.colors.textMuted,
    fontSize: 10,
    marginTop: 2
  },
  activityDone: {
    color: theme.colors.success,
    fontSize: 12,
    fontWeight: "900"
  },
  activityWarn: {
    color: theme.colors.warning
  },
  activityStatus: {
    fontSize: 11,
    fontWeight: "800",
    textTransform: "capitalize"
  },
  photoCountBadge: {
    backgroundColor: theme.colors.primary,
    borderRadius: 16,
    paddingHorizontal: 12,
    paddingVertical: 6
  },
  photoCountText: {
    color: theme.colors.onAccent,
    fontSize: 13,
    fontWeight: "800"
  },
  storageHeader: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between"
  },
  storagePercent: {
    color: theme.colors.primary,
    fontSize: 14,
    fontWeight: "800"
  },
  storageBarTrack: {
    backgroundColor: theme.colors.track,
    borderRadius: 6,
    height: 10,
    marginTop: 14,
    overflow: "hidden"
  },
  storageBarFill: {
    backgroundColor: theme.colors.primary,
    borderRadius: 6,
    height: "100%"
  },
  storageBarFillFull: {
    backgroundColor: theme.colors.danger
  },
  storageCaption: {
    color: theme.colors.textMuted,
    fontSize: 13,
    marginTop: 8,
    textAlign: "center"
  },
  galleryState: {
    alignItems: "center",
    paddingVertical: 32
  },
  photoGrid: {
    flexDirection: "row",
    flexWrap: "wrap",
    gap: 8
  },
  photoCell: {
    width: "48%"
  },
  photoThumb: {
    aspectRatio: 1,
    backgroundColor: theme.colors.track,
    borderRadius: 17,
    overflow: "hidden",
    width: "100%"
  },
  photoThumbImage: {
    height: "100%",
    width: "100%"
  },
  photoThumbOverlay: {
    alignItems: "center",
    ...StyleSheet.absoluteFillObject,
    justifyContent: "center"
  },
  videoTile: {
    alignItems: "center",
    aspectRatio: 1,
    backgroundColor: theme.colors.track,
    borderRadius: 17,
    justifyContent: "center",
    width: "100%"
  },
  videoPlayBadge: {
    alignItems: "center",
    backgroundColor: theme.colors.overlay,
    borderRadius: 15,
    bottom: 6,
    height: 30,
    justifyContent: "center",
    position: "absolute",
    right: 6,
    width: 30
  },
  videoContainer: {
    alignItems: "center",
    flex: 1,
    justifyContent: "center"
  },
  videoPlayer: {
    height: "100%",
    width: "100%"
  },
  videoError: {
    alignItems: "center",
    gap: 8
  },
  videoErrorText: {
    color: theme.colors.textFaint,
    fontSize: 14
  },
  viewerState: {
    alignItems: "center",
    ...StyleSheet.absoluteFillObject,
    gap: 12,
    justifyContent: "center"
  },
  viewerStateText: {
    color: theme.colors.textFaint,
    fontSize: 14
  },
  viewerRetryButton: {
    backgroundColor: theme.colors.viewerButton,
    borderRadius: 20,
    marginTop: 4,
    paddingHorizontal: 20,
    paddingVertical: 10
  },
  viewerRetryText: {
    color: theme.colors.onAccent,
    fontSize: 14,
    fontWeight: "700"
  },
  tileBadge: {
    alignItems: "center",
    backgroundColor: theme.colors.overlay,
    borderRadius: 12,
    height: 24,
    justifyContent: "center",
    left: 6,
    position: "absolute",
    top: 6,
    width: 24
  },
  favBadge: {
    alignItems: "center",
    backgroundColor: theme.colors.overlay,
    borderRadius: 12,
    bottom: 6,
    height: 24,
    justifyContent: "center",
    position: "absolute",
    right: 6,
    width: 24
  },
  searchRow: {
    gap: 10,
    marginBottom: 12
  },
  pinchHint: {
    alignItems: "center",
    flexDirection: "row",
    gap: 5,
    marginBottom: 12
  },
  pinchHintText: {
    color: theme.colors.textFaint,
    fontSize: 12,
    fontWeight: "600"
  },
  searchBox: {
    alignItems: "center",
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: 14,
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
  filterChip: {
    alignItems: "center",
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: 20,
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
  typeStatRow: {
    alignItems: "center",
    flexDirection: "row",
    gap: 8,
    marginTop: 10
  },
  typeStatLabel: {
    color: theme.colors.text,
    fontSize: 14,
    fontWeight: "600",
    width: 84
  },
  typeStatCount: {
    color: theme.colors.textMuted,
    fontSize: 12,
    width: 60
  },
  typeStatBar: {
    backgroundColor: theme.colors.track,
    borderRadius: 4,
    flex: 1,
    height: 8,
    overflow: "hidden"
  },
  typeStatFill: {
    borderRadius: 4,
    height: 8
  },
  typeStatBytes: {
    color: theme.colors.textMuted,
    fontSize: 12,
    minWidth: 56,
    textAlign: "right"
  },
  trashBadge: {
    alignItems: "center",
    backgroundColor: theme.colors.overlay,
    borderRadius: 13,
    height: 26,
    justifyContent: "center",
    position: "absolute",
    right: 6,
    top: 6,
    width: 26
  },
  galleryMeta: {
    color: theme.colors.textMuted,
    fontSize: 13,
    marginTop: 12,
    textAlign: "center"
  },
  galleryTabs: {
    backgroundColor: theme.colors.track,
    borderRadius: 12,
    flexDirection: "row",
    padding: 2
  },
  galleryTab: {
    borderRadius: 10,
    paddingHorizontal: 14,
    paddingVertical: 5
  },
  galleryTabActive: {
    backgroundColor: theme.colors.card
  },
  galleryTabText: {
    color: theme.colors.textMuted,
    fontSize: 13,
    fontWeight: "700"
  },
  galleryTabTextActive: {
    color: theme.colors.primary
  },
  selectionTitle: {
    color: theme.colors.text,
    flex: 1,
    fontSize: 18,
    fontWeight: "800",
    marginLeft: 10
  },
  selectionIcon: {
    alignItems: "center",
    borderRadius: 10,
    height: 38,
    justifyContent: "center",
    width: 38
  },
  uploadStrip: {
    alignItems: "center",
    backgroundColor: theme.colors.primarySoft,
    borderRadius: 12,
    flexDirection: "row",
    paddingHorizontal: 12,
    paddingVertical: 8
  },
  uploadStripText: {
    color: theme.colors.primary,
    flex: 1,
    fontSize: 12,
    fontWeight: "700"
  },
  backupBanner: {
    alignItems: "center",
    borderRadius: 12,
    flexDirection: "row",
    gap: 8,
    paddingHorizontal: 12,
    paddingVertical: 9
  },
  backupBannerOk: {
    backgroundColor: theme.colors.successSoft
  },
  backupBannerWarn: {
    backgroundColor: theme.colors.warningSoft
  },
  backupBannerText: {
    color: theme.colors.text,
    flex: 1,
    fontSize: 12,
    fontWeight: "700"
  },
  backupBannerButton: {
    backgroundColor: theme.colors.primary,
    borderRadius: 9,
    paddingHorizontal: 12,
    paddingVertical: 6
  },
  backupBannerButtonText: {
    color: theme.colors.onAccent,
    fontSize: 11,
    fontWeight: "800"
  },
  filterScroll: {
    flexGrow: 0
  },
  timelineHeader: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between",
    marginBottom: 8,
    marginTop: 6
  },
  timelineTitle: {
    color: theme.colors.textSecondary,
    fontSize: 12,
    fontWeight: "900",
    letterSpacing: 0.8
  },
  timelineCount: {
    color: theme.colors.textMuted,
    fontSize: 11,
    fontWeight: "700"
  },
  photoStatusBadge: {
    alignItems: "center",
    backgroundColor: theme.colors.overlay,
    borderRadius: 9,
    bottom: 7,
    height: 18,
    justifyContent: "center",
    position: "absolute",
    right: 7,
    width: 18
  },
  photoStatusBadgePending: {
    left: 7,
    right: undefined
  },
  photoFavBadge: {
    alignItems: "center",
    backgroundColor: theme.colors.overlay,
    borderRadius: 9,
    height: 18,
    justifyContent: "center",
    left: 7,
    position: "absolute",
    top: 7,
    width: 18
  },
  photoCheck: {
    alignItems: "center",
    backgroundColor: theme.colors.overlayLight,
    borderColor: theme.colors.textFaint,
    borderRadius: 10,
    borderWidth: 1,
    height: 20,
    justifyContent: "center",
    left: 7,
    position: "absolute",
    top: 7,
    width: 20
  },
  photoCheckOn: {
    backgroundColor: theme.colors.primary,
    borderColor: theme.colors.primary
  },
  photoBusy: {
    alignItems: "center",
    backgroundColor: theme.colors.overlay,
    borderRadius: 17,
    bottom: 0,
    justifyContent: "center",
    left: 0,
    position: "absolute",
    right: 0,
    top: 0
  },
  sheetOverlay: {
    backgroundColor: theme.colors.scrim,
    flex: 1,
    justifyContent: "flex-end"
  },
  fabSheet: {
    backgroundColor: theme.colors.card,
    borderTopLeftRadius: 24,
    borderTopRightRadius: 24,
    paddingBottom: 28,
    paddingHorizontal: 16,
    paddingTop: 10
  },
  sheetHandle: {
    alignSelf: "center",
    backgroundColor: theme.colors.borderStrong,
    borderRadius: 3,
    height: 4,
    marginBottom: 14,
    width: 38
  },
  fabSheetTitle: {
    color: theme.colors.text,
    fontSize: 16,
    fontWeight: "800",
    marginBottom: 10
  },
  fabSheetAction: {
    alignItems: "center",
    borderColor: theme.colors.border,
    borderRadius: 14,
    borderWidth: 1,
    flexDirection: "row",
    gap: 12,
    marginTop: 8,
    padding: 12
  },
  fabSheetIcon: {
    alignItems: "center",
    backgroundColor: theme.colors.primarySoft,
    borderRadius: 11,
    height: 36,
    justifyContent: "center",
    width: 36
  },
  fabSheetActionText: {
    color: theme.colors.text,
    fontSize: 14,
    fontWeight: "800"
  },
  collectionsHeader: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between"
  },
  createAlbumButton: {
    alignItems: "center",
    backgroundColor: theme.colors.primary,
    borderRadius: 10,
    flexDirection: "row",
    gap: 6,
    paddingHorizontal: 14,
    paddingVertical: 9
  },
  createAlbumText: {
    color: theme.colors.onAccent,
    fontSize: 14,
    fontWeight: "800"
  },
  albumGrid: {
    flexDirection: "row",
    flexWrap: "wrap",
    gap: 12
  },
  albumTile: {
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: 12,
    borderWidth: 1,
    padding: 10,
    width: "47.5%"
  },
  albumCover: {
    aspectRatio: 1,
    borderRadius: 8,
    overflow: "hidden",
    width: "100%"
  },
  albumCoverEmpty: {
    alignItems: "center",
    backgroundColor: theme.colors.surface,
    borderRadius: 8,
    height: "100%",
    justifyContent: "center",
    width: "100%"
  },
  albumTileInfo: {
    marginTop: 8
  },
  albumTileName: {
    color: theme.colors.text,
    fontSize: 14,
    fontWeight: "800"
  },
  albumTileCount: {
    color: theme.colors.textMuted,
    fontSize: 12,
    marginTop: 2
  },
  albumTileActions: {
    flexDirection: "row",
    gap: 4,
    justifyContent: "flex-end",
    marginTop: 6
  },
  iconButton: {
    alignItems: "center",
    borderRadius: 8,
    height: 34,
    justifyContent: "center",
    width: 34
  },
  albumDetailHeader: {
    alignItems: "center",
    flexDirection: "row",
    gap: 10
  },
  backButton: {
    alignItems: "center",
    backgroundColor: theme.colors.primarySoft,
    borderRadius: 10,
    height: 38,
    justifyContent: "center",
    width: 38
  },
  albumDetailTitleWrap: {
    flex: 1
  },
  albumDetailTitle: {
    color: theme.colors.text,
    fontSize: 18,
    fontWeight: "800"
  },
  albumDetailSubtitle: {
    color: theme.colors.textMuted,
    fontSize: 13,
    marginTop: 2
  },
  addToAlbumButton: {
    alignItems: "center",
    alignSelf: "flex-start",
    backgroundColor: theme.colors.primarySoft,
    borderRadius: 10,
    flexDirection: "row",
    gap: 6,
    paddingHorizontal: 14,
    paddingVertical: 9
  },
  addToAlbumText: {
    color: theme.colors.primary,
    fontSize: 14,
    fontWeight: "800"
  },
  pickerCard: {
    backgroundColor: theme.colors.card,
    borderRadius: 16,
    height: "85%",
    padding: 20
  },
  pickerHeader: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between"
  },
  pickerScroll: {
    flex: 1,
    marginTop: 12
  },
  pickerInAlbum: {
    alignItems: "center",
    backgroundColor: theme.colors.primary,
    borderRadius: 10,
    height: 20,
    justifyContent: "center",
    position: "absolute",
    right: 4,
    top: 4,
    width: 20
  },
  pickerCheck: {
    alignItems: "center",
    backgroundColor: theme.colors.overlayLight,
    borderColor: theme.colors.textFaint,
    borderRadius: 10,
    borderWidth: 1,
    height: 20,
    justifyContent: "center",
    position: "absolute",
    right: 4,
    top: 4,
    width: 20
  },
  pickerCheckOn: {
    backgroundColor: theme.colors.primary,
    borderColor: theme.colors.primary
  },
  fab: {
    alignItems: "center",
    backgroundColor: theme.colors.primary,
    borderRadius: 30,
    bottom: 96,
    elevation: 6,
    height: 60,
    justifyContent: "center",
    position: "absolute",
    right: 20,
    shadowColor: theme.colors.primary,
    shadowOffset: { width: 0, height: 4 },
    shadowOpacity: 0.35,
    shadowRadius: 8,
    width: 60
  },
  viewerBackdrop: {
    backgroundColor: theme.colors.viewerBackdrop,
    flex: 1
  },
  viewerPager: {
    flex: 1
  },
  viewerPage: {
    alignItems: "center",
    justifyContent: "center"
  },
  zoomArea: {
    flex: 1,
    height: "100%",
    width: "100%"
  },
  viewerImage: {
    height: "100%",
    width: "100%"
  },
  viewerHeader: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between",
    left: 16,
    position: "absolute",
    right: 16,
    top: 16
  },
  viewerTitle: {
    color: theme.colors.onAccent,
    flex: 1,
    fontSize: 15,
    fontWeight: "700",
    marginRight: 12
  },
  viewerHeaderActions: {
    flexDirection: "row",
    gap: 10
  },
  viewerIconButton: {
    alignItems: "center",
    backgroundColor: theme.colors.viewerButton,
    borderRadius: 20,
    height: 40,
    justifyContent: "center",
    width: 40
  },
  viewerFooter: {
    alignItems: "center",
    bottom: 16,
    flexDirection: "row",
    justifyContent: "space-between",
    left: 16,
    position: "absolute",
    right: 16
  },
  viewerFooterInfo: {
    flex: 1,
    gap: 2
  },
  viewerMeta: {
    color: theme.colors.viewerMeta,
    fontSize: 12
  },
  viewerHashRow: {
    alignItems: "center",
    flexDirection: "row",
    gap: 8,
    marginTop: 4
  },
  viewerHash: {
    color: theme.colors.viewerHash,
    fontFamily: Platform.OS === "ios" ? "Menlo" : "monospace",
    fontSize: 11
  },
  viewerVerifyButton: {
    alignItems: "center",
    backgroundColor: theme.colors.viewerButton,
    borderRadius: 6,
    justifyContent: "center",
    minHeight: 24,
    paddingHorizontal: 8
  },
  viewerVerifyText: {
    color: theme.colors.onAccent,
    fontSize: 11,
    fontWeight: "700"
  },
  viewerVerifyBad: {
    color: theme.colors.dangerText,
    fontSize: 11,
    fontWeight: "700"
  },
  viewerCounter: {
    color: theme.colors.onAccent,
    fontSize: 13,
    fontWeight: "700",
    marginLeft: 12
  },
  smallButton: {
    paddingHorizontal: 16,
    paddingVertical: 10
  },
  jobRow: {
    alignItems: "center",
    borderBottomColor: theme.colors.divider,
    borderBottomWidth: 1,
    flexDirection: "row",
    gap: 12,
    paddingVertical: 10
  },
  jobBadge: {
    alignItems: "flex-end"
  },
  jobBadgeText: {
    fontSize: 12,
    fontWeight: "800",
    textTransform: "capitalize"
  },
  jobModalCard: {
    maxHeight: "80%"
  },
  jobItemList: {
    marginBottom: 12,
    marginTop: 8
  },
  jobItemRow: {
    alignItems: "center",
    borderBottomColor: theme.colors.divider,
    borderBottomWidth: 1,
    flexDirection: "row",
    gap: 12,
    paddingVertical: 8
  },
  jobItemStatus: {
    fontSize: 12,
    fontWeight: "700",
    textTransform: "capitalize"
  },
  jobItemError: {
    color: theme.colors.danger,
    fontSize: 12,
    marginTop: 2
  },
  syncRow: {
    flexDirection: "row",
    gap: 12
  },
  syncField: {
    flex: 1
  },
  adminWrap: {
    flex: 1
  },
  adminHeader: {
    gap: 16,
    paddingHorizontal: 24,
    paddingTop: 16
  },
  adminTitle: {
    color: theme.colors.text,
    fontSize: 24,
    fontWeight: "800"
  },
  adminScroll: {
    flex: 1,
    marginTop: 16
  },
  adminScrollContent: {
    gap: 16,
    paddingBottom: 116,
    paddingHorizontal: 24
  },
  userLoading: {
    marginTop: 12
  },
  adminSummary: {
    flexDirection: "row",
    gap: 10
  },
  adminSummaryStat: {
    alignItems: "center",
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: 14,
    borderWidth: 1,
    flex: 1,
    paddingVertical: 14
  },
  adminSummaryValue: {
    color: theme.colors.text,
    fontSize: 17,
    fontWeight: "800"
  },
  adminSummaryLabel: {
    color: theme.colors.textMuted,
    fontSize: 11,
    fontWeight: "700",
    marginTop: 2
  },
  raidExplain: {
    backgroundColor: theme.colors.primarySoft,
    borderRadius: 10,
    gap: 3,
    marginTop: 10,
    padding: 10
  },
  raidExplainTitle: {
    color: theme.colors.primary,
    fontSize: 13,
    fontWeight: "800",
    marginBottom: 2
  },
  raidExplainLine: {
    color: theme.colors.text,
    fontSize: 12
  },
  raidWarning: {
    color: theme.colors.warning,
    fontSize: 12,
    fontWeight: "600",
    marginTop: 10
  },
  userRow: {
    alignItems: "center",
    borderTopColor: theme.colors.divider,
    borderTopWidth: 1,
    flexDirection: "row",
    justifyContent: "space-between",
    paddingVertical: 12
  },
  userInfo: {
    flex: 1,
    gap: 2,
    minWidth: 0,
    paddingRight: 10
  },
  userNameRow: {
    alignItems: "center",
    flexDirection: "row",
    gap: 8
  },
  userName: {
    color: theme.colors.text,
    fontSize: 16,
    fontWeight: "700"
  },
  youBadge: {
    backgroundColor: theme.colors.primarySoft,
    borderRadius: 8,
    paddingHorizontal: 7,
    paddingVertical: 2
  },
  youBadgeText: {
    color: theme.colors.primary,
    fontSize: 10,
    fontWeight: "900",
    letterSpacing: 0.5
  },
  userRole: {
    color: theme.colors.textMuted,
    fontSize: 13,
    marginTop: 2
  },
  userUsageRow: {
    alignItems: "center",
    flexDirection: "row",
    gap: 8,
    marginTop: 6
  },
  userUsageTrack: {
    backgroundColor: theme.colors.track,
    borderRadius: 4,
    flex: 1,
    height: 6,
    maxWidth: 140,
    overflow: "hidden"
  },
  userUsageFill: {
    backgroundColor: theme.colors.primary,
    borderRadius: 4,
    height: 6
  },
  userUsageText: {
    color: theme.colors.textMuted,
    fontSize: 11,
    fontWeight: "600"
  },
  userActions: {
    alignItems: "center",
    flexDirection: "row",
    gap: 8
  },
  editButton: {
    borderColor: theme.colors.primary,
    borderRadius: 6,
    borderWidth: 1,
    paddingHorizontal: 14,
    paddingVertical: 8
  },
  editText: {
    color: theme.colors.primary,
    fontSize: 14,
    fontWeight: "800"
  },
  selfTag: {
    color: theme.colors.primary,
    fontSize: 14,
    fontWeight: "800"
  },
  deleteButton: {
    borderColor: theme.colors.danger,
    borderRadius: 6,
    borderWidth: 1,
    paddingHorizontal: 14,
    paddingVertical: 8
  },
  deleteText: {
    color: theme.colors.danger,
    fontSize: 14,
    fontWeight: "800"
  },
  statusPanel: {
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: 18,
    borderWidth: 1,
    padding: 18
  },
  panelTitle: {
    color: theme.colors.text,
    fontSize: 20,
    fontWeight: "800"
  },
  panelBody: {
    color: theme.colors.textSecondary,
    fontSize: 15,
    lineHeight: 22,
    marginTop: 8
  },
  role: {
    color: theme.colors.primary,
    fontSize: 14,
    fontWeight: "800",
    marginTop: 16
  },
  secondaryButton: {
    alignItems: "center",
    borderColor: theme.colors.primary,
    borderRadius: 12,
    borderWidth: 1,
    minHeight: 52,
    justifyContent: "center"
  },
  secondaryText: {
    color: theme.colors.primary,
    fontSize: 16,
    fontWeight: "800"
  },
  pressed: {
    opacity: 0.8
  },
  disabled: {
    opacity: 0.6
  },
  modalOverlay: {
    backgroundColor: theme.colors.scrim,
    flex: 1,
    justifyContent: "center",
    padding: 24
  },
  modalCard: {
    backgroundColor: theme.colors.card,
    borderRadius: 20,
    gap: 12,
    padding: 20
  },
  modalTitle: {
    color: theme.colors.text,
    fontSize: 20,
    fontWeight: "800",
    marginBottom: 4
  },
  switchRow: {
    alignItems: "center",
    flexDirection: "row",
    gap: 12,
    justifyContent: "space-between",
    marginTop: 4
  },
  switchLabelWrap: {
    flex: 1
  },
  switchLabel: {
    color: theme.colors.textSecondary,
    fontSize: 14,
    fontWeight: "700"
  },
  switchHint: {
    color: theme.colors.textMuted,
    fontSize: 12,
    marginTop: 2
  },
  settingsHeaderRow: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between"
  },
  accountBadge: {
    alignItems: "center",
    backgroundColor: theme.colors.primarySoft,
    borderRadius: 12,
    flexDirection: "row",
    gap: 5,
    paddingHorizontal: 10,
    paddingVertical: 5
  },
  accountBadgeText: {
    color: theme.colors.primary,
    fontSize: 12,
    fontWeight: "800"
  },
  hintText: {
    color: theme.colors.textMuted,
    fontSize: 13
  },
  modalActions: {
    flexDirection: "row",
    gap: 12,
    marginTop: 4
  },
  modalSecondary: {
    flex: 1,
    marginTop: 8
  },
  modalPrimary: {
    flex: 1,
    marginTop: 8
  },
  dangerButton: {
    alignItems: "center",
    borderColor: theme.colors.danger,
    borderRadius: 10,
    borderWidth: 1,
    justifyContent: "center",
    marginTop: 8,
    minHeight: 48
  },
  dangerText: {
    color: theme.colors.danger,
    fontSize: 15,
    fontWeight: "800"
  },
  roleBadge: {
    backgroundColor: theme.colors.primary,
    borderRadius: 16,
    paddingHorizontal: 12,
    paddingVertical: 6
  },
  headerActions: {
    alignItems: "center",
    flexDirection: "row",
    gap: 10
  },
  headerButton: {
    marginTop: 0
  },
  breadcrumbRow: {
    flexDirection: "row",
    flexWrap: "wrap",
    gap: 4,
    marginBottom: 4,
    marginTop: 10
  },
  breadcrumbLink: {
    color: theme.colors.primary,
    fontSize: 14,
    fontWeight: "700"
  },
  docRow: {
    alignItems: "center",
    borderTopColor: theme.colors.divider,
    borderTopWidth: 1,
    flexDirection: "row",
    gap: 10,
    justifyContent: "space-between",
    paddingVertical: 12
  },
  docMain: {
    alignItems: "center",
    flex: 1,
    flexDirection: "row",
    gap: 10,
    minWidth: 0
  },
  docActions: {
    alignItems: "center",
    flexDirection: "row",
    gap: 8
  },
  docList: {
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: theme.radius.lg,
    borderWidth: 1,
    elevation: 1,
    overflow: "hidden",
    paddingHorizontal: 13
  },
  docRowCompact: {
    alignItems: "center",
    borderBottomColor: theme.colors.divider,
    borderBottomWidth: 1,
    flexDirection: "row",
    paddingVertical: 11
  },
  docTypeIcon: {
    alignItems: "center",
    backgroundColor: theme.colors.primarySoft,
    borderRadius: 11,
    height: 38,
    justifyContent: "center",
    width: 38
  },
  docStatusLine: {
    color: theme.colors.successText,
    fontSize: 11,
    marginTop: 2
  },
  moreButton: {
    alignItems: "center",
    borderRadius: 8,
    height: 34,
    justifyContent: "center",
    width: 34
  },
  docActionButton: {
    alignItems: "center",
    borderRadius: 8,
    height: 30,
    justifyContent: "center",
    width: 28
  },
  breadcrumbBack: {
    alignItems: "center",
    flexDirection: "row",
    gap: 6,
    marginBottom: 4,
    marginTop: 10
  },
  breadcrumbBackText: {
    color: theme.colors.primary,
    flex: 1,
    fontSize: 13,
    fontWeight: "700"
  },
  rowIconButton: {
    padding: 4
  },
  iconTextButton: {
    alignItems: "center",
    justifyContent: "center",
    paddingHorizontal: 6,
    paddingVertical: 8
  },
  roleBadgeText: {
    color: theme.colors.onAccent,
    fontSize: 13,
    fontWeight: "800"
  },
  homeMeta: {
    color: theme.colors.textMuted,
    fontSize: 13,
    marginTop: 12,
    textAlign: "center"
  },
  modeRow: {
    flexDirection: "row",
    gap: 12,
    marginTop: 12
  },
  modeButton: {
    alignItems: "center",
    borderColor: theme.colors.borderStrong,
    borderRadius: 8,
    borderWidth: 1,
    flex: 1,
    justifyContent: "center",
    paddingHorizontal: 8,
    paddingVertical: 12
  },
  modeButtonActive: {
    backgroundColor: theme.colors.primary,
    borderColor: theme.colors.primary
  },
  modeButtonText: {
    color: theme.colors.textSecondary,
    fontSize: 14,
    fontWeight: "700"
  },
  modeButtonTextActive: {
    color: theme.colors.onAccent
  },
  driveRow: {
    alignItems: "center",
    borderTopColor: theme.colors.divider,
    borderTopWidth: 1,
    flexDirection: "row",
    justifyContent: "space-between",
    marginTop: 12,
    paddingTop: 10
  },
  driveStatus: {
    borderRadius: 12,
    paddingHorizontal: 10,
    paddingVertical: 4
  },
  driveOnline: {
    backgroundColor: theme.colors.successSoft
  },
  driveOffline: {
    backgroundColor: theme.colors.dangerSoft
  },
  driveStatusText: {
    fontSize: 12,
    fontWeight: "800"
  },
  driveStatusTextOnline: {
    color: theme.colors.successText
  },
  driveStatusTextOffline: {
    color: theme.colors.dangerText
  },
  themeGrid: {
    flexDirection: "row",
    flexWrap: "wrap",
    gap: 10,
    marginTop: 12
  },
  themeCard: {
    alignItems: "center",
    backgroundColor: theme.colors.card,
    borderColor: theme.colors.border,
    borderRadius: 12,
    borderWidth: 1,
    padding: 10,
    width: "47.5%"
  },
  themeCardActive: {
    borderColor: theme.colors.primary,
    borderWidth: 1.5
  },
  themeSwatch: {
    borderRadius: 8,
    height: 44,
    overflow: "hidden",
    padding: 6,
    width: "100%"
  },
  themeSwatchCard: {
    borderRadius: 5,
    gap: 3,
    padding: 5,
    width: "100%"
  },
  themeSwatchAccent: {
    borderRadius: 3,
    height: 5,
    width: "60%"
  },
  themeSwatchLine: {
    borderRadius: 2,
    height: 3,
    opacity: 0.9,
    width: "80%"
  },
  themeSwatchLineDim: {
    opacity: 0.5,
    width: "50%"
  },
  themeCardRow: {
    alignItems: "center",
    flexDirection: "row",
    gap: 6,
    marginTop: 8,
    width: "100%"
  },
  themeCardText: {
    flex: 1,
    gap: 2
  },
  themeCardName: {
    color: theme.colors.text,
    fontSize: 13,
    fontWeight: "800"
  },
  themeCardDesc: {
    color: theme.colors.textMuted,
    fontSize: 10,
    lineHeight: 13
  },
  protectionHeader: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between"
  },
  protectionTitleWrap: {
    flex: 1,
    gap: 2,
    marginRight: 10
  },
  protectionSubtitle: {
    color: theme.colors.textMuted,
    fontSize: 12
  },
  protectionBadge: {
    alignItems: "center",
    borderRadius: 16,
    flexDirection: "row",
    gap: 5,
    paddingHorizontal: 10,
    paddingVertical: 5
  },
  protectionBadgeText: {
    fontSize: 12,
    fontWeight: "800",
    textTransform: "uppercase"
  },
  protectionBig: {
    fontSize: 26,
    fontWeight: "800",
    marginTop: 14
  },
  protectionBars: {
    gap: 8,
    marginTop: 14
  },
  protectionBarRow: {
    alignItems: "center",
    flexDirection: "row",
    gap: 8
  },
  protectionBarLabel: {
    fontSize: 12,
    fontWeight: "800",
    minWidth: 34
  },
  protectionBarTrack: {
    backgroundColor: theme.colors.track,
    borderRadius: 4,
    flex: 1,
    height: 8,
    overflow: "hidden"
  },
  protectionBarFill: {
    borderRadius: 4,
    height: 8
  },
  protectionBarCount: {
    color: theme.colors.textMuted,
    fontSize: 12,
    minWidth: 24,
    textAlign: "right"
  },
  protectionFooter: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between",
    marginTop: 16
  }
  });
};
