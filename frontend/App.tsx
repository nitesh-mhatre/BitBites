import { StatusBar } from "expo-status-bar";
import { useEffect, useState } from "react";
import {
  ActivityIndicator,
  Alert,
  KeyboardAvoidingView,
  Platform,
  Pressable,
  SafeAreaView,
  StyleSheet,
  Text,
  TextInput,
  View
} from "react-native";

import { AuthUser, getBootstrapState, login, logout, me, register } from "./src/api";
import { clearToken, getSavedToken, saveToken } from "./src/storage";

type Mode = "loading" | "register" | "login" | "home";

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
        setMode("home");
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
    setMode("home");
  }

  async function handleRegister(username: string, password: string) {
    await register(username, password, token);
    const response = await login(username, password);
    await saveToken(response.token);
    setToken(response.token);
    setUser(response.user);
    setMode("home");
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
    <SafeAreaView style={styles.safeArea}>
      <StatusBar style="dark" />
      {mode === "loading" ? (
        <View style={styles.center}>
          <ActivityIndicator size="large" color="#0f766e" />
        </View>
      ) : mode === "home" && user ? (
        <HomeScreen user={user} onLogout={handleLogout} />
      ) : (
        <AuthScreen
          mode={mode}
          onSubmit={mode === "register" ? handleRegister : handleLogin}
          onToggle={mode === "register" ? () => setMode("login") : undefined}
        />
      )}
    </SafeAreaView>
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
      <View style={styles.brandBlock}>
        <Text style={styles.brand}>BitBites</Text>
        <Text style={styles.subtitle}>
          {isRegister ? "Create the first admin account" : "Sign in to your backup device"}
        </Text>
      </View>

      <View style={styles.form}>
        <Text style={styles.label}>Username</Text>
        <TextInput
          autoCapitalize="none"
          autoCorrect={false}
          onChangeText={setUsername}
          placeholder="admin"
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
          disabled={busy}
          onPress={submit}
          style={({ pressed }) => [styles.primaryButton, pressed && styles.pressed, busy && styles.disabled]}
        >
          <Text style={styles.primaryText}>{busy ? "Working..." : isRegister ? "Create Account" : "Log In"}</Text>
        </Pressable>

        {onToggle ? (
          <Pressable onPress={onToggle} style={styles.linkButton}>
            <Text style={styles.linkText}>I already have an account</Text>
          </Pressable>
        ) : null}
      </View>
    </KeyboardAvoidingView>
  );
}

function HomeScreen({ user, onLogout }: { user: AuthUser; onLogout: () => Promise<void> }) {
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

      <Pressable
        disabled={busy}
        onPress={submitLogout}
        style={({ pressed }) => [styles.secondaryButton, pressed && styles.pressed, busy && styles.disabled]}
      >
        <Text style={styles.secondaryText}>{busy ? "Logging out..." : "Log Out"}</Text>
      </Pressable>
    </View>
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
    justifyContent: "center",
    paddingHorizontal: 24
  },
  brandBlock: {
    marginBottom: 28
  },
  brand: {
    color: "#0f172a",
    fontSize: 42,
    fontWeight: "800",
    letterSpacing: 0
  },
  subtitle: {
    color: "#475569",
    fontSize: 16,
    lineHeight: 24,
    marginTop: 8
  },
  form: {
    gap: 12
  },
  label: {
    color: "#334155",
    fontSize: 14,
    fontWeight: "700"
  },
  input: {
    backgroundColor: "#ffffff",
    borderColor: "#cbd5e1",
    borderRadius: 8,
    borderWidth: 1,
    color: "#0f172a",
    fontSize: 16,
    minHeight: 52,
    paddingHorizontal: 14
  },
  primaryButton: {
    alignItems: "center",
    backgroundColor: "#0f766e",
    borderRadius: 8,
    minHeight: 52,
    justifyContent: "center",
    marginTop: 8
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
  }
});
