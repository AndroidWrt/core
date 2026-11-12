// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.boot;

import org.androidwrt.core.util.Prefs;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.provider.Settings;

/**
 * Starts AndroidWrt after boot (when enabled) and refreshes the installed binaries after this app was updated.
 * Direct-boot aware: with a lock screen PIN, Android sends BOOT_COMPLETED only after the first unlock, so a router
 * nobody unlocks would never come up. LOCKED_BOOT_COMPLETED starts it right away; BOOT_COMPLETED of the same boot is
 * then skipped.
 */
public class BootReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context ctx, Intent intent) {
        String action = intent.getAction();
        if (Intent.ACTION_LOCKED_BOOT_COMPLETED.equals(action) || Intent.ACTION_BOOT_COMPLETED.equals(action)) {
            if (!Prefs.autostart(ctx)) return;
            int boot = Settings.Global.getInt(ctx.getContentResolver(), Settings.Global.BOOT_COUNT, 0);
            if (boot != 0 && boot == Prefs.startedBoot(ctx)) return;
            Prefs.setStartedBoot(ctx, boot);
            StarterService.start(ctx, "boot");
        } else if (Intent.ACTION_MY_PACKAGE_REPLACED.equals(action)) {
            StarterService.start(ctx, "update");
        }
    }
}
