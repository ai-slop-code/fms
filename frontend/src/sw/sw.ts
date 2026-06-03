/// <reference lib="webworker" />
import { cleanupOutdatedCaches, precacheAndRoute } from 'workbox-precaching'

declare const self: ServiceWorkerGlobalScope

// Precache the built app shell. Read endpoints (`GET /api/*`) are deliberately
// NOT runtime-cached: reads come from Dexie, not the network (Architecture §9,
// spec §7). Only static assets injected here are cached.
precacheAndRoute(self.__WB_MANIFEST)
cleanupOutdatedCaches()

self.addEventListener('message', (event) => {
  if (event.data?.type === 'SKIP_WAITING') {
    void self.skipWaiting()
  }
})

// Background sync: on a sync event, ask all clients to run the engine loop.
self.addEventListener('sync', () => {
  void self.clients.matchAll().then((clients) => {
    for (const client of clients) {
      client.postMessage({ type: 'SYNC_NOW' })
    }
  })
})
