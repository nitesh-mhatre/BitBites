# BitBites

Portable Raspberry Pi backup appliance with a Go backend and Expo/React Native frontend.

## Milestone 1: Authentication

This repo now has:

- `backend/`: Go REST API for bootstrap, register, login, current user, and logout.
- `frontend/`: Expo app screens for first-admin registration, login, session restore, and logout.

The first registered user becomes the admin. After that, new users must be created by an authenticated admin.

## Backend

```bash
cd backend
go run ./cmd/bitbites-server
```

Default API URL: `http://localhost:8080`

## Frontend

```bash
cd frontend
npm install
npm start
```

Set `EXPO_PUBLIC_API_URL` if the app needs to reach the Pi or another machine:

```bash
EXPO_PUBLIC_API_URL=http://192.168.1.50:8080 npm start
```
