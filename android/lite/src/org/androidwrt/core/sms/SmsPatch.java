// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.sms;

import org.androidwrt.core.util.Hidden;

import android.content.Context;
import android.telephony.TelephonyManager;

import org.json.JSONArray;
import org.json.JSONObject;

/**
 * Runs inside com.android.phone (reborn/sms.go injects it) on a build with config_sms_capable=false, whose telephony
 * framework drops every incoming message and refuses to send. The phone process decides that once, when it builds its
 * SMS objects; this changes what it decided, in memory, for every phone (SIM slot):
 * <ul>
 *   <li>the inbound handlers (GSM, CDMA): mSmsReceiveDisabled = false</li>
 *   <li>the dispatchers (GSM, CDMA, IMS): mSmsSendDisabled = false, mSmsCapable = true, and a TelephonyManager that
 *       reports the device SMS capable (SmsTelephonyManager), which Samsung's SMSDispatcher.sendRawPdu asks before
 *       every message</li>
 * </ul>
 * A restart of the phone process undoes it.
 */
public final class SmsPatch {
    private SmsPatch() {}

    private static final String[] HANDLERS = {"mGsmInboundSmsHandler", "mCdmaInboundSmsHandler"};
    private static final String[] DISPATCHERS = {"mGsmDispatcher", "mCdmaDispatcher", "mImsSmsDispatcher"};

    /** Entry point (reborn/inject.go); the reply lists what was changed per phone */
    public static String apply() {
        try {
            return Hidden.reply(run(), null);
        } catch (Throwable t) {
            return Hidden.reply(null, t);
        }
    }

    private static JSONObject run() throws Exception {
        Object[] phones = (Object[]) Hidden.callStatic("com.android.internal.telephony.PhoneFactory", "getPhones");
        JSONArray list = new JSONArray();
        for (Object phone : phones) {
            Object controller = Hidden.get(Hidden.call(phone, "getIccSmsInterfaceManager"), "mDispatchersController");
            JSONObject p = new JSONObject().put("phone", Hidden.call(phone, "getPhoneId"));
            int receive = 0, send = 0;
            for (String name : HANDLERS) {
                Object h = Hidden.get(controller, name);
                if (h == null) continue;
                Hidden.set(h, "mSmsReceiveDisabled", false);
                receive++;
            }
            for (String name : DISPATCHERS) {
                Object d = Hidden.get(controller, name);
                if (d == null) continue;
                Hidden.set(d, "mSmsSendDisabled", false);
                Hidden.set(d, "mSmsCapable", true);
                TelephonyManager tm = (TelephonyManager) Hidden.get(d, "mTelephonyManager");
                if (tm != null && !tm.isSmsCapable()) {
                    Context c = (Context) Hidden.get(tm, "mContext");
                    Hidden.set(d, "mTelephonyManager", new SmsTelephonyManager(c, (Integer) Hidden.get(tm, "mSubId")));
                }
                send++;
            }
            list.put(p.put("receive", receive).put("send", send));
        }
        return new JSONObject().put("phones", list);
    }
}
