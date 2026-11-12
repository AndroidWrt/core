// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package android.telephony;

import android.content.Context;

/**
 * Compile-time stand-in for the framework's TelephonyManager, with the hidden constructor that SmsTelephonyManager
 * calls (the one createForSubscriptionId uses). Only for building android/lite/hidden/src; it is not packaged.
 */
public class TelephonyManager {
    public TelephonyManager(Context context, int subId) {
        throw new RuntimeException("Stub!");
    }

    public boolean isSmsCapable() {
        throw new RuntimeException("Stub!");
    }
}
