import AsyncStorage from "@react-native-async-storage/async-storage";

const TOKEN_KEY = "bitbites.authToken";
const TILE_MODE_KEY = "bitbites.galleryTileMode";
const TILE_SCALE_KEY = "bitbites.galleryTileScale";

export function getSavedToken() {
  return AsyncStorage.getItem(TOKEN_KEY);
}

export function saveToken(token: string) {
  return AsyncStorage.setItem(TOKEN_KEY, token);
}

export function clearToken() {
  return AsyncStorage.removeItem(TOKEN_KEY);
}

export function getSavedTileMode() {
  return AsyncStorage.getItem(TILE_MODE_KEY);
}

export function saveTileMode(mode: string) {
  return AsyncStorage.setItem(TILE_MODE_KEY, mode);
}

export function getSavedTileScale() {
  return AsyncStorage.getItem(TILE_SCALE_KEY);
}

export function saveTileScale(scale: string) {
  return AsyncStorage.setItem(TILE_SCALE_KEY, scale);
}
