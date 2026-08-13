import { Ionicons } from "@expo/vector-icons";
import { createBottomTabNavigator } from "@react-navigation/bottom-tabs";
import { NavigationContainer } from "@react-navigation/native";
import * as ImagePicker from "expo-image-picker";
import * as MediaLibrary from "expo-media-library";
import { StatusBar } from "expo-status-bar";
import { useEffect, useState } from "react";
import {
  ActivityIndicator,
  Alert,
  Image,
  KeyboardAvoidingView,
  Modal,
  Platform,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Switch,
  Text,
  TextInput,
  View
} from "react-native";
import { SafeAreaProvider, SafeAreaView } from "react-native-safe-area-context";

import {
  AuthUser,
  BackedUpFile,
  deleteFile,
  deleteUser,
  fileContentUrl,
  getBootstrapState,
  listFiles,
  listUsers,
  login,
  logout,
  me,
  register,
  resetUserData,
  updateUser,
  uploadFile
} from "./src/api";
import { clearToken, getSavedToken, saveToken } from "./src/storage";

type Mode = "loading" | "register" | "login" | "main";

export default function App() {
  const [mode, setMode] = useState<Mode>("loading");
  const [token, setToken] = useState<string | null>(null);
  const [user, setUser] = useState<AuthUser | null>(null);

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
    <SafeAreaProvider>
      <StatusBar style="dark" />
      {mode === "loading" ? (
        <SafeAreaView style={styles.safeArea}>
          <View style={styles.center}>
            <ActivityIndicator size="large" color="#0f766e" />
          </View>
        </SafeAreaView>
      ) : mode === "main" && user && token ? (
        <NavigationContainer>
          <MainTabs user={user} token={token} onLogout={handleLogout} />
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
    </SafeAreaProvider>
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
          <View style={styles.logoBadge}>
            <Text style={styles.logoText}>BB</Text>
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
            placeholderTextColor="#94a3b8"
            style={styles.input}
            value={username}
          />

          <Text style={styles.label}>Password</Text>
          <View style={styles.passwordRow}>
            <TextInput
              onChangeText={setPassword}
              placeholder={isRegister ? "At least 8 characters" : "Your password"}
              placeholderTextColor="#94a3b8"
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

function HomeScreen({
  user,
  onLogout
}: {
  user: AuthUser;
  onLogout: () => Promise<void>;
}) {
  const [busy, setBusy] = useState(false);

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

  return (
    <View style={styles.home}>
      <View>
        <Text style={styles.brand}>BitBites</Text>
        <Text style={styles.subtitle}>Signed in as {user.username}</Text>
      </View>

      <View style={styles.statusPanel}>
        <Text style={styles.panelTitle}>Auth milestone ready</Text>
        <Text style={styles.panelBody}>
          Your session token is active. Backup, gallery, documents, and music screens can now build on this login state.
        </Text>
        <Text style={styles.role}>{user.isAdmin ? "Admin account" : "Standard account"}</Text>
      </View>

      <View style={styles.homeActions}>
        <Pressable
          disabled={busy}
          onPress={submitLogout}
          style={({ pressed }) => [styles.secondaryButton, pressed && styles.pressed, busy && styles.disabled]}
        >
          <Text style={styles.secondaryText}>{busy ? "Logging out..." : "Log Out"}</Text>
        </Pressable>
      </View>
    </View>
  );
}

const Tab = createBottomTabNavigator();

function MainTabs({
  user,
  token,
  onLogout
}: {
  user: AuthUser;
  token: string;
  onLogout: () => Promise<void>;
}) {
  return (
    <Tab.Navigator
      screenOptions={{
        headerShown: false,
        tabBarActiveTintColor: "#0f766e",
        tabBarInactiveTintColor: "#64748b",
        tabBarStyle: {
          backgroundColor: "#ffffff",
          borderTopColor: "#d9e2dc"
        }
      }}
    >
      <Tab.Screen
        name="Home"
        options={{
          tabBarIcon: ({ color, size }) => <Ionicons name="home" color={color} size={size} />
        }}
      >
        {() => <HomeScreen user={user} onLogout={onLogout} />}
      </Tab.Screen>
      <Tab.Screen
        name="Gallery"
        options={{
          tabBarIcon: ({ color, size }) => <Ionicons name="images" color={color} size={size} />
        }}
      >
        {() => <GalleryScreen user={user} token={token} />}
      </Tab.Screen>
      <Tab.Screen
        name="Documents"
        options={{
          tabBarIcon: ({ color, size }) => <Ionicons name="document-text" color={color} size={size} />
        }}
      >
        {() => <DocumentsScreen user={user} />}
      </Tab.Screen>
      <Tab.Screen
        name="Music"
        options={{
          tabBarIcon: ({ color, size }) => <Ionicons name="musical-notes" color={color} size={size} />
        }}
      >
        {() => <MusicScreen user={user} />}
      </Tab.Screen>
      <Tab.Screen
        name="Settings"
        options={{
          tabBarIcon: ({ color, size }) => <Ionicons name="settings" color={color} size={size} />
        }}
      >
        {() => <SettingsScreen user={user} />}
      </Tab.Screen>
      {user.isAdmin ? (
        <Tab.Screen
          name="Admin"
          options={{
            tabBarIcon: ({ color, size }) => (
              <Ionicons name="shield-checkmark" color={color} size={size} />
            )
          }}
        >
          {() => <AdminScreen token={token} currentUser={user} />}
        </Tab.Screen>
      ) : null}
    </Tab.Navigator>
  );
}

type LocalPhoto = {
  assetId: string;
  uri: string;
  fileName: string;
  mimeType: string;
};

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

function GalleryScreen({ user, token }: { user: AuthUser; token: string }) {
  const [serverFiles, setServerFiles] = useState<BackedUpFile[]>([]);
  const [localPhotos, setLocalPhotos] = useState<LocalPhoto[]>([]);
  const [uploadedLocalUris, setUploadedLocalUris] = useState<Set<string>>(new Set());
  const [loading, setLoading] = useState(true);
  const [picking, setPicking] = useState(false);
  const [uploadingUri, setUploadingUri] = useState<string | null>(null);
  const [deletingId, setDeletingId] = useState<number | null>(null);

  async function refresh() {
    const response = await listFiles(token);
    setServerFiles(response.files ?? []);
  }

  async function loadLocalPhotos() {
    if (Platform.OS === "web") {
      return;
    }
    const permission = await MediaLibrary.requestPermissionsAsync(false, ["photo"]);
    if (!permission.granted) {
      return;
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
    setLocalPhotos(
      assets.map((asset) => ({
        assetId: asset.id,
        uri: asset.uri,
        fileName: asset.filename,
        mimeType: mimeTypeForFile(asset.filename)
      }))
    );
  }

  useEffect(() => {
    Promise.all([refresh(), loadLocalPhotos()])
      .catch((error) =>
        Alert.alert("Could not load gallery", error instanceof Error ? error.message : "Try again.")
      )
      .finally(() => setLoading(false));
  }, [token]);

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
        mediaTypes: ["images"],
        allowsMultipleSelection: true,
        quality: 1
      });
      if (!result.canceled && result.assets.length > 0) {
        let failed = 0;
        for (const photo of result.assets) {
          try {
            await uploadFile(token, {
              uri: photo.uri,
              name: photo.fileName ?? `photo-${Date.now()}-${photo.uri.slice(-8)}.jpg`,
              mimeType: photo.mimeType ?? "image/jpeg"
            });
            setUploadedLocalUris((prev) => new Set(prev).add(photo.uri));
          } catch {
            failed += 1;
          }
        }
        await refresh();
        if (failed > 0) {
          Alert.alert(
            "Some uploads failed",
            `${failed} of ${result.assets.length} selected photos could not be uploaded.`
          );
        }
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

  async function uploadLocalPhoto(photo: LocalPhoto) {
    setUploadingUri(photo.uri);
    try {
      await uploadFile(token, {
        uri: photo.uri,
        name: photo.fileName,
        mimeType: photo.mimeType
      });
      setUploadedLocalUris((prev) => new Set(prev).add(photo.uri));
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
    } catch (error) {
      Alert.alert("Could not delete photo", error instanceof Error ? error.message : "Try again.");
    } finally {
      setDeletingId(null);
    }
  }

  function serverPhotoSource(file: BackedUpFile) {
    const uri = fileContentUrl(file.id);
    if (Platform.OS === "web") {
      return { uri: `${uri}?token=${encodeURIComponent(token)}` };
    }
    return { uri, headers: { Authorization: `Bearer ${token}` } };
  }

  const totalBytes = serverFiles.reduce((sum, file) => sum + file.size, 0);
  const quotaBytes = user.storageQuotaMB > 0 ? user.storageQuotaMB * 1024 * 1024 : 0;
  const usedFraction = quotaBytes > 0 ? Math.min(totalBytes / quotaBytes, 1) : 0;
  const percentUsed = Math.round(usedFraction * 100);
  const nearFull = quotaBytes > 0 && usedFraction >= 0.9;

  const localPending = localPhotos.filter((photo) => !uploadedLocalUris.has(photo.uri));
  const totalPhotos = serverFiles.length + localPending.length;

  return (
    <View style={styles.galleryRoot}>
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
            tintColor="#0f766e"
          />
        }
        style={styles.galleryScroll}
      >
        <View style={styles.galleryHeader}>
          <View>
            <Text style={styles.adminTitle}>Gallery</Text>
            <Text style={styles.gallerySubtitle}>Signed in as {user.username}</Text>
          </View>
          <View style={styles.photoCountBadge}>
            <Text style={styles.photoCountText}>
              {uploadingUri !== null
                ? "Uploading…"
                : `${totalPhotos} ${totalPhotos === 1 ? "photo" : "photos"}`}
            </Text>
          </View>
        </View>

        <View style={styles.statusPanel}>
          <View style={styles.storageHeader}>
            <Text style={styles.panelTitle}>Storage used</Text>
            <Text style={styles.storagePercent}>
              {quotaBytes > 0 ? `${percentUsed}%` : ""}
            </Text>
          </View>
          <View style={styles.storageBarTrack}>
            <View
              style={[
                styles.storageBarFill,
                { width: `${Math.max(usedFraction * 100, totalBytes > 0 ? 2 : 0)}%` },
                nearFull && styles.storageBarFillFull
              ]}
            />
          </View>
          <Text style={styles.storageCaption}>
            {quotaBytes > 0
              ? `${formatBytes(totalBytes)} of ${formatBytes(quotaBytes)} used`
              : `${formatBytes(totalBytes)} used · unlimited quota`}
          </Text>
        </View>

        {loading ? (
          <View style={styles.galleryState}>
            <ActivityIndicator color="#0f766e" />
          </View>
        ) : totalPhotos === 0 ? (
          <View style={styles.statusPanel}>
            <Text style={styles.panelTitle}>No photos yet</Text>
            <Text style={styles.panelBody}>
              Photos from this device and backed-up photos will appear here. Tap the + button to
              add photos.
            </Text>
          </View>
        ) : (
          <>
            <View style={styles.photoGrid}>
              {serverFiles.map((file) => (
                <View key={`server-${file.id}`} style={styles.photoCell}>
                  <Image source={serverPhotoSource(file)} style={styles.photoThumb} />
                  <View style={styles.tileBadge}>
                    <Ionicons name="cloud-done" color="#ffffff" size={12} />
                  </View>
                  <Pressable
                    disabled={deletingId === file.id}
                    onPress={() => confirmDelete(file)}
                    style={({ pressed }) => [styles.trashBadge, pressed && styles.pressed]}
                  >
                    <Ionicons
                      name={deletingId === file.id ? "hourglass" : "trash"}
                      color="#ffffff"
                      size={14}
                    />
                  </Pressable>
                </View>
              ))}
              {localPending.map((photo) => (
                <Pressable
                  disabled={uploadingUri === photo.uri}
                  key={`local-${photo.assetId}`}
                  onPress={() => uploadLocalPhoto(photo)}
                  style={({ pressed }) => [styles.photoCell, pressed && styles.pressed]}
                >
                  <Image source={{ uri: photo.uri }} style={styles.photoThumb} />
                  <View style={styles.tileBadge}>
                    {uploadingUri === photo.uri ? (
                      <ActivityIndicator color="#ffffff" size="small" />
                    ) : (
                      <Ionicons name="cloud-upload" color="#ffffff" size={12} />
                    )}
                  </View>
                </Pressable>
              ))}
            </View>
            <Text style={styles.galleryMeta}>
              {serverFiles.length} backed up · {localPending.length} on this phone
            </Text>
          </>
        )}
      </ScrollView>

      <Pressable
        disabled={picking || uploadingUri !== null}
        onPress={addPhotos}
        style={({ pressed }) => [
          styles.fab,
          (picking || uploadingUri !== null) && styles.disabled,
          pressed && styles.pressed
        ]}
      >
        <Ionicons name="add" color="#ffffff" size={30} />
      </Pressable>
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

function DocumentsScreen({ user }: { user: AuthUser }) {
  return (
    <View style={styles.placeholderWrap}>
      <Text style={styles.adminTitle}>Documents</Text>
      <Text style={styles.subtitle}>Signed in as {user.username}</Text>

      <View style={styles.statusPanel}>
        <Text style={styles.panelTitle}>Coming soon</Text>
        <Text style={styles.panelBody}>
          Files and documents backed up on this device will appear here.
        </Text>
      </View>
    </View>
  );
}

function MusicScreen({ user }: { user: AuthUser }) {
  return (
    <View style={styles.placeholderWrap}>
      <Text style={styles.adminTitle}>Music</Text>
      <Text style={styles.subtitle}>Signed in as {user.username}</Text>

      <View style={styles.statusPanel}>
        <Text style={styles.panelTitle}>Coming soon</Text>
        <Text style={styles.panelBody}>
          Music and audio backed up on this device will appear here.
        </Text>
      </View>
    </View>
  );
}

function SettingsScreen({ user }: { user: AuthUser }) {
  return (
    <View style={styles.placeholderWrap}>
      <Text style={styles.adminTitle}>Settings</Text>
      <Text style={styles.subtitle}>Signed in as {user.username}</Text>

      <View style={styles.statusPanel}>
        <Text style={styles.panelTitle}>Account</Text>
        <Text style={styles.panelBody}>Username: {user.username}</Text>
        <Text style={styles.panelBody}>Role: {user.isAdmin ? "Admin" : "Standard"}</Text>
        <Text style={styles.panelBody}>
          Storage quota: {user.storageQuotaMB > 0 ? `${user.storageQuotaMB} MB` : "Unlimited"}
        </Text>
      </View>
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

  async function refresh() {
    const response = await listUsers(token);
    setUsers(response.users);
  }

  useEffect(() => {
    refresh()
      .catch((error) =>
        Alert.alert("Could not load users", error instanceof Error ? error.message : "Try again.")
      )
      .finally(() => setLoading(false));
  }, []);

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
        <Text style={styles.adminTitle}>Manage Users</Text>
        <Text style={styles.subtitle}>Signed in as {currentUser.username}</Text>
      </View>

      <ScrollView style={styles.adminScroll} contentContainerStyle={styles.adminScrollContent}>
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

        <View style={styles.statusPanel}>
          <Text style={styles.panelTitle}>Users ({users.length})</Text>
          {loading ? (
            <ActivityIndicator color="#0f766e" style={styles.userLoading} />
          ) : users.length === 0 ? (
            <Text style={styles.panelBody}>No users yet.</Text>
          ) : (
            users.map((user) => (
              <View key={user.id} style={styles.userRow}>
                <View style={styles.userInfo}>
                  <Text style={styles.userName}>{user.username}</Text>
                  <Text style={styles.userRole}>
                    {user.isAdmin ? "Admin" : "Standard"} ·{" "}
                    {user.storageQuotaMB > 0 ? `${user.storageQuotaMB} MB` : "Unlimited storage"}
                  </Text>
                </View>
                <View style={styles.userActions}>
                  <Pressable
                    onPress={() => openEdit(user)}
                    style={({ pressed }) => [styles.editButton, pressed && styles.pressed]}
                  >
                    <Text style={styles.editText}>Edit</Text>
                  </Pressable>
                  {user.id === currentUser.id ? (
                    <Text style={styles.selfTag}>You</Text>
                  ) : (
                    <Pressable
                      disabled={deletingId === user.id}
                      onPress={() => confirmDelete(user)}
                      style={({ pressed }) => [
                        styles.deleteButton,
                        pressed && styles.pressed,
                        deletingId === user.id && styles.disabled
                      ]}
                    >
                      <Text style={styles.deleteText}>
                        {deletingId === user.id ? "Deleting..." : "Delete"}
                      </Text>
                    </Pressable>
                  )}
                </View>
              </View>
            ))
          )}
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
              placeholderTextColor="#94a3b8"
              style={styles.input}
              value={editUsername}
            />

            <Text style={styles.label}>New password (leave blank to keep current)</Text>
            <TextInput
              onChangeText={setEditPassword}
              placeholder="At least 8 characters"
              placeholderTextColor="#94a3b8"
              secureTextEntry
              style={styles.input}
              value={editPassword}
            />

            <View style={styles.switchRow}>
              <Text style={styles.switchLabel}>Admin role</Text>
              <Switch
                disabled={editing?.id === currentUser.id}
                onValueChange={setEditIsAdmin}
                thumbColor={editIsAdmin ? "#0f766e" : "#e2e8f0"}
                trackColor={{ false: "#cbd5e1", true: "#99c7c1" }}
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
              placeholderTextColor="#94a3b8"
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

const styles = StyleSheet.create({
  safeArea: {
    flex: 1,
    backgroundColor: "#f7faf8"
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
    backgroundColor: "#0f766e",
    borderRadius: 36,
    elevation: 4,
    height: 72,
    justifyContent: "center",
    marginBottom: 18,
    shadowColor: "#0f766e",
    shadowOffset: { width: 0, height: 4 },
    shadowOpacity: 0.3,
    shadowRadius: 8,
    width: 72
  },
  logoText: {
    color: "#ffffff",
    fontSize: 28,
    fontWeight: "900",
    letterSpacing: 1
  },
  brand: {
    color: "#0f172a",
    fontSize: 38,
    fontWeight: "800",
    letterSpacing: 0
  },
  subtitle: {
    color: "#475569",
    fontSize: 16,
    lineHeight: 24,
    marginTop: 8,
    textAlign: "center"
  },
  formCard: {
    backgroundColor: "#ffffff",
    borderColor: "#d9e2dc",
    borderRadius: 16,
    borderWidth: 1,
    elevation: 2,
    gap: 12,
    padding: 20,
    shadowColor: "#0f172a",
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
    borderColor: "#cbd5e1",
    borderRadius: 10,
    borderWidth: 1,
    justifyContent: "center",
    minHeight: 52,
    paddingHorizontal: 14
  },
  eyeText: {
    color: "#0f766e",
    fontSize: 14,
    fontWeight: "800"
  },
  label: {
    color: "#334155",
    fontSize: 14,
    fontWeight: "700"
  },
  input: {
    backgroundColor: "#ffffff",
    borderColor: "#cbd5e1",
    borderRadius: 10,
    borderWidth: 1,
    color: "#0f172a",
    fontSize: 16,
    minHeight: 52,
    paddingHorizontal: 14
  },
  primaryButton: {
    alignItems: "center",
    backgroundColor: "#0f766e",
    borderRadius: 10,
    elevation: 3,
    minHeight: 52,
    justifyContent: "center",
    marginTop: 8,
    shadowColor: "#0f766e",
    shadowOffset: { width: 0, height: 4 },
    shadowOpacity: 0.25,
    shadowRadius: 8
  },
  primaryText: {
    color: "#ffffff",
    fontSize: 16,
    fontWeight: "800"
  },
  linkButton: {
    alignItems: "center",
    paddingVertical: 12
  },
  linkText: {
    color: "#0f766e",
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
    paddingBottom: 96,
    paddingHorizontal: 24,
    paddingTop: 16
  },
  galleryHeader: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between"
  },
  gallerySubtitle: {
    color: "#475569",
    fontSize: 14,
    marginTop: 2
  },
  photoCountBadge: {
    backgroundColor: "#0f766e",
    borderRadius: 16,
    paddingHorizontal: 12,
    paddingVertical: 6
  },
  photoCountText: {
    color: "#ffffff",
    fontSize: 13,
    fontWeight: "800"
  },
  storageHeader: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between"
  },
  storagePercent: {
    color: "#0f766e",
    fontSize: 14,
    fontWeight: "800"
  },
  storageBarTrack: {
    backgroundColor: "#e2e8f0",
    borderRadius: 6,
    height: 10,
    marginTop: 14,
    overflow: "hidden"
  },
  storageBarFill: {
    backgroundColor: "#0f766e",
    borderRadius: 6,
    height: "100%"
  },
  storageBarFillFull: {
    backgroundColor: "#dc2626"
  },
  storageCaption: {
    color: "#64748b",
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
    width: "31%"
  },
  photoThumb: {
    aspectRatio: 1,
    backgroundColor: "#e2e8f0",
    borderRadius: 8,
    width: "100%"
  },
  tileBadge: {
    alignItems: "center",
    backgroundColor: "rgba(15, 23, 42, 0.65)",
    borderRadius: 12,
    height: 24,
    justifyContent: "center",
    left: 6,
    position: "absolute",
    top: 6,
    width: 24
  },
  trashBadge: {
    alignItems: "center",
    backgroundColor: "rgba(15, 23, 42, 0.65)",
    borderRadius: 13,
    height: 26,
    justifyContent: "center",
    position: "absolute",
    right: 6,
    top: 6,
    width: 26
  },
  galleryMeta: {
    color: "#64748b",
    fontSize: 13,
    marginTop: 12,
    textAlign: "center"
  },
  fab: {
    alignItems: "center",
    backgroundColor: "#0f766e",
    borderRadius: 30,
    bottom: 24,
    elevation: 6,
    height: 60,
    justifyContent: "center",
    position: "absolute",
    right: 20,
    shadowColor: "#0f766e",
    shadowOffset: { width: 0, height: 4 },
    shadowOpacity: 0.35,
    shadowRadius: 8,
    width: 60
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
    color: "#0f172a",
    fontSize: 24,
    fontWeight: "800"
  },
  adminScroll: {
    flex: 1,
    marginTop: 16
  },
  adminScrollContent: {
    gap: 16,
    paddingBottom: 24,
    paddingHorizontal: 24
  },
  userLoading: {
    marginTop: 12
  },
  userRow: {
    alignItems: "center",
    borderTopColor: "#e2e8f0",
    borderTopWidth: 1,
    flexDirection: "row",
    justifyContent: "space-between",
    paddingVertical: 12
  },
  userInfo: {
    gap: 2
  },
  userName: {
    color: "#0f172a",
    fontSize: 16,
    fontWeight: "700"
  },
  userRole: {
    color: "#64748b",
    fontSize: 13,
    marginTop: 2
  },
  userActions: {
    alignItems: "center",
    flexDirection: "row",
    gap: 8
  },
  editButton: {
    borderColor: "#0f766e",
    borderRadius: 6,
    borderWidth: 1,
    paddingHorizontal: 14,
    paddingVertical: 8
  },
  editText: {
    color: "#0f766e",
    fontSize: 14,
    fontWeight: "800"
  },
  selfTag: {
    color: "#0f766e",
    fontSize: 14,
    fontWeight: "800"
  },
  deleteButton: {
    borderColor: "#dc2626",
    borderRadius: 6,
    borderWidth: 1,
    paddingHorizontal: 14,
    paddingVertical: 8
  },
  deleteText: {
    color: "#dc2626",
    fontSize: 14,
    fontWeight: "800"
  },
  statusPanel: {
    backgroundColor: "#ffffff",
    borderColor: "#d9e2dc",
    borderRadius: 8,
    borderWidth: 1,
    padding: 18
  },
  panelTitle: {
    color: "#0f172a",
    fontSize: 20,
    fontWeight: "800"
  },
  panelBody: {
    color: "#475569",
    fontSize: 15,
    lineHeight: 22,
    marginTop: 8
  },
  role: {
    color: "#0f766e",
    fontSize: 14,
    fontWeight: "800",
    marginTop: 16
  },
  secondaryButton: {
    alignItems: "center",
    borderColor: "#0f766e",
    borderRadius: 8,
    borderWidth: 1,
    minHeight: 52,
    justifyContent: "center"
  },
  secondaryText: {
    color: "#0f766e",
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
    backgroundColor: "rgba(15, 23, 42, 0.55)",
    flex: 1,
    justifyContent: "center",
    padding: 24
  },
  modalCard: {
    backgroundColor: "#ffffff",
    borderRadius: 16,
    gap: 12,
    padding: 20
  },
  modalTitle: {
    color: "#0f172a",
    fontSize: 20,
    fontWeight: "800",
    marginBottom: 4
  },
  switchRow: {
    alignItems: "center",
    flexDirection: "row",
    justifyContent: "space-between",
    marginTop: 4
  },
  switchLabel: {
    color: "#334155",
    fontSize: 14,
    fontWeight: "700"
  },
  hintText: {
    color: "#64748b",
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
    borderColor: "#dc2626",
    borderRadius: 10,
    borderWidth: 1,
    justifyContent: "center",
    marginTop: 8,
    minHeight: 48
  },
  dangerText: {
    color: "#dc2626",
    fontSize: 15,
    fontWeight: "800"
  }
});
