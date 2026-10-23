import { N_ } from './i18n'

// The backend returns only a code (+ technical detail). Here the code is mapped to a msgid, which t() then translates.
// Wherever a LuCI source string exists it is used, to reuse its official translations in 42 languages.

export const ERRORS = {
  unauthorized: N_('A new login is required since the authentication session expired.'),
  bad_credentials: N_('Invalid username and/or password! Please try again.'),
  wrong_old_password: N_('The old password is incorrect.'),
  bad_request: N_('Invalid request.'),
  save_failed: N_('Failed to save the configuration.'),
  apply_failed: N_('Failed to apply the configuration.'),
  sub_fetch_failed: N_('Failed to download the subscription.'),
  no_nodes_parsed: N_('No valid nodes were found.'),
  unknown_log: N_('Unknown log.'),
  unknown_component: N_('Unknown component.'),
  update_failed: N_('Update failed.'),
  no_usb_nic: N_('No USB network adapter detected. Plug in a Type-C Ethernet adapter and switch the port to WAN (host) mode first.'),
  static_ip_required: N_('An IPv4 address is required for the static address protocol.'),
  set_ip_failed: N_('Failed to set the IP address.'),
  pppoe_user_required: N_('A PAP/CHAP username is required for PPPoE.'),
  dhcp_failed: N_('The DHCP client failed.'),
  no_dhcp_client: N_('No DHCP client is available. Use a static address, or install the udhcpc package.'),
  pppd_failed: N_('pppd failed to start; the rp-pppoe plugin may be missing.'),
  role_switch_failed: N_('Failed to switch the Type-C data role.'),
  ssh_failed: N_('The SSH service failed to start.'),
  ssh_key_invalid: N_('The given SSH public key is invalid. Please supply proper public RSA, ED25519 or ECDSA keys.'),
  ssh_key_exists: N_('The given SSH public key has already been added.'),
  backup_invalid: N_('The uploaded backup archive is not readable'),
  backup_failed: N_('Failed to create the backup archive.'),
  restore_failed: N_('Failed to restore the backup.'),
  reset_failed: N_('Failed to reset the configuration.'),
  root_required: N_('Requires root'),
  vpn_unavailable: N_('VPN mode (for devices without root) needs the AndroidWrt companion app, which is still in development.'),
  network: N_('Unable to reach the device.'),
}

export const RESULTS = {
  saved_applied: N_('Configuration changes applied.'),
  applied: N_('Configuration changes applied.'),
  wan_validated: N_('Validation passed: {{iface}} will be configured as WAN using {{proto}}.'),
  wan_static_up: N_('Static WAN is up on {{iface}}.'),
  wan_pppoe_started: N_('PPPoE dial-up started on {{iface}}.'),
  wan_dhcp_ok: N_('DHCP lease obtained on {{iface}}.'),
  core_updated: N_('{{component}} has been updated to {{version}}.'),
  subs_updated: N_('{{nodes}} nodes updated, {{failed}} subscriptions failed.'),
  nodes_deleted: N_('{{n}} nodes deleted.'),
  rules_updated: N_('{{n}} rule lists updated, {{failed}} failed.'),
  restored: N_('The backup has been restored and the services restarted.'),
  reset_done: N_('All settings have been reset to defaults.'),
}

/** Turn an error thrown by api into text in the current language (technical detail appended as-is) */
export function errorText(t, e) {
  const base = e?.code ? t(ERRORS[e.code] || e.code) : (e?.message || String(e))
  return e?.detail ? `${base} (${e.detail})` : base
}

/** Turn {result, params} into text in the current language */
export function resultText(t, r) {
  if (!r?.result) return t('Configuration changes applied.')
  return t(RESULTS[r.result] || r.result, r.params || {})
}
