import AsyncStorage from "@react-native-async-storage/async-storage";

const TOKEN_KEY = "bitbites.authToken";

export function getSavedToken() {
  return AsyncStorage.getItem(TOKEN_KEY);
}

export function saveToken(token: string) {
  return AsyncStorage.setItem(TOKEN_KEY, token);
}

export function clearToken() {
  return AsyncStorage.removeItem(TOKEN_KEY);
}
