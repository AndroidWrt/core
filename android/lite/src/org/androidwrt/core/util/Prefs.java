// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.util;

import android.content.Context;
import android.content.SharedPreferences;
import android.os.UserManager;

/**
 * Settings in device-protected storage: the boot receiver runs before the first unlock (direct boot), when the
 * credential-protected storage of a device with a lock screen PIN cannot be read yet.
 */
public final class Prefs {
    private Prefs() {}

    private static final String NAME = "lite";
    private static volatile boolean migrated;

    private static SharedPreferences sp(Context ctx) {
        Context de = ctx.createDeviceProtectedStorageContext();
        if (!migrated && ctx.getSystemService(UserManager.class).isUserUnlocked()) {
            de.moveSharedPreferencesFrom(ctx, NAME); // settings of versions that kept them in credential storage
            migrated = true;
        }
        return de.getSharedPreferences(NAME, Context.MODE_PRIVATE);
    }

    public static boolean autostart(Context ctx) {
        return sp(ctx).getBoolean("autostart", true);
    }

    public static void setAutostart(Context ctx, boolean on) {
        sp(ctx).edit().putBoolean("autostart", on).apply();
    }

    /** The boot already handled: LOCKED_BOOT_COMPLETED and BOOT_COMPLETED both arrive on a device with a lock screen */
    public static int startedBoot(Context ctx) {
        return sp(ctx).getInt("startedBoot", -1);
    }

    public static void setStartedBoot(Context ctx, int boot) {
        sp(ctx).edit().putInt("startedBoot", boot).apply();
    }
}
