// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.sms;

import android.content.Context;
import android.telephony.TelephonyManager;

/**
 * The TelephonyManager SmsPatch gives the phone process's SMS dispatchers: the same as theirs (context, subscription),
 * but SMS capable. isSmsCapable() otherwise reads config_sms_capable, and Samsung's SMSDispatcher.sendRawPdu asks it
 * before every message.
 *
 * <p>The constructor it calls is hidden, so this class is built against android/lite/hidden/stubs (android/build.sh).
 */
public final class SmsTelephonyManager extends TelephonyManager {
    public SmsTelephonyManager(Context context, int subId) {
        super(context, subId);
    }

    @Override
    public boolean isSmsCapable() {
        return true;
    }
}
