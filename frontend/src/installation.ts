// Only a fresh, explicitly marked installation resets this origin's Lite preferences.
// Ordinary builds and reloads preserve the user's choices and offline write markers.
const installation = import.meta.env.VITE_LITE_INSTALLATION
if (installation) {
  const marker = 'lite.installation'
  const settings = new Set([
    'theme', 'sub2api_locale', 'table-page-size', 'sub2api:ip-geo-cache:v1',
    'account-cards-compact', 'account-filter-values', 'account-table-sort',
    'user-usage-hidden-columns', 'user-usage-error-hidden-columns',
    'ops_monitoring_enabled_cached', 'ops_realtime_monitoring_enabled_cached', 'ops_query_mode_default_cached'
  ])
  for (const storage of [localStorage, sessionStorage]) {
    if (storage.getItem(marker) === installation) continue
    for (const key of Object.keys(storage)) {
      if (settings.has(key) || key.startsWith('lite.') || key.startsWith('procurement.') ||
          key.startsWith('sub2api:admin:account-duplicate:')) storage.removeItem(key)
    }
    storage.setItem(marker, installation)
  }
}
