// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.sms;

import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.telephony.SmsManager;
import android.util.Base64;

import org.json.JSONObject;

import java.nio.charset.StandardCharsets;
import java.util.ArrayList;

/**
 * Sends short messages for rebornd (reborn/sms.go) and reports how each part went. Not exported: rebornd sends the
 * request as root, and the results come back through this app's own PendingIntents.
 *
 * <pre>am broadcast -n org.androidwrt.core/.sms.SmsSender -a org.androidwrt.core.SMS_SEND --es id ID --es to NUMBER --es body64 BASE64 --ei subId N</pre>
 *
 * Every part's result becomes a "status" file in the spool directory (SmsReceiver): result is Activity.RESULT_OK or
 * one of SmsManager's RESULT_ERROR_* codes; -1 means the request never reached the telephony service.
 */
public class SmsSender extends BroadcastReceiver {
    static final String ACTION_SEND = "org.androidwrt.core.SMS_SEND";
    static final String ACTION_SENT = "org.androidwrt.core.SMS_SENT";

    private static void status(Context ctx, String id, int part, int parts, int result, int error, String detail) {
        try {
            JSONObject o = new JSONObject().put("id", id).put("part", part).put("parts", parts).put("result", result).put("error", error);
            if (detail != null) o.put("detail", detail);
            SmsReceiver.spool(ctx, "status", o);
        } catch (Exception ignored) {
        }
    }

    @Override
    @SuppressWarnings("deprecation") // SmsManager.getSmsManagerForSubscriptionId: the replacement needs API 31
    public void onReceive(Context ctx, Intent in) {
        String id = in.getStringExtra("id");
        if (id == null) return;
        if (ACTION_SENT.equals(in.getAction())) {
            status(ctx, id, in.getIntExtra("part", 0), in.getIntExtra("parts", 1), getResultCode(), in.getIntExtra("errorCode", 0), null);
            return;
        }
        if (!ACTION_SEND.equals(in.getAction())) return;
        try {
            String to = in.getStringExtra("to");
            String body = new String(Base64.decode(in.getStringExtra("body64"), Base64.DEFAULT), StandardCharsets.UTF_8);
            int subId = in.getIntExtra("subId", -1);
            SmsManager sm = subId >= 0 ? SmsManager.getSmsManagerForSubscriptionId(subId) : SmsManager.getDefault();
            ArrayList<String> parts = sm.divideMessage(body);
            ArrayList<PendingIntent> sent = new ArrayList<>();
            for (int i = 0; i < parts.size(); i++) {
                // A distinct data URI per part keeps the PendingIntents apart. Mutable (the default below API 31), so
                // the framework can add its errorCode extra.
                Intent r = new Intent(ACTION_SENT, Uri.parse("awrt-sms:" + id + "/" + i), ctx, SmsSender.class)
                        .putExtra("id", id).putExtra("part", i).putExtra("parts", parts.size());
                sent.add(PendingIntent.getBroadcast(ctx, 0, r, PendingIntent.FLAG_ONE_SHOT));
            }
            sm.sendMultipartTextMessage(to, null, parts, sent, null);
        } catch (Exception e) {
            status(ctx, id, -1, 0, -1, 0, e.toString());
        }
    }
}
