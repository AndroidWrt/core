// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.sms;

import org.androidwrt.core.R;
import org.androidwrt.core.ui.PanelActivity;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.telephony.SmsMessage;

import org.json.JSONObject;

import java.io.File;
import java.io.FileOutputStream;
import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;

/**
 * Incoming short messages for rebornd (reborn/sms.go). Android hands SMS_RECEIVED to every app holding RECEIVE_SMS,
 * which rebornd grants as root. This app is not the default SMS app (on builds with SMS turned off, such as the SCR01's,
 * no app can be one), so nothing is stored in the telephony provider: each message becomes one JSON file in the spool
 * directory, which rebornd reads and deletes. The same directory carries the results of messages sent through SmsSender.
 *
 * <p>Spool files are written under a dot name and renamed when complete, so rebornd never reads half a file.
 */
public class SmsReceiver extends BroadcastReceiver {
    private static final String CHANNEL = "sms";
    /** rebornd's reception probe (reborn/sms.go): a message injected from "AndroidWrt" that nobody should see */
    private static final String PROBE = "AWRT-PROBE:";
    private static final SecureRandom RND = new SecureRandom();

    /** /data/user_de/0/org.androidwrt.core/files/sms: device-protected, so it works before the first unlock */
    static File spoolDir(Context ctx) {
        File d = new File(ctx.createDeviceProtectedStorageContext().getFilesDir(), "sms");
        d.mkdirs();
        return d;
    }

    static void spool(Context ctx, String kind, JSONObject o) {
        try {
            o.put("kind", kind);
            String name = kind + "-" + System.currentTimeMillis() + "-" + Integer.toHexString(RND.nextInt()) + ".json";
            File dir = spoolDir(ctx);
            File tmp = new File(dir, "." + name);
            try (FileOutputStream out = new FileOutputStream(tmp)) {
                out.write(o.toString().getBytes(StandardCharsets.UTF_8));
                out.getFD().sync();
            }
            if (!tmp.renameTo(new File(dir, name))) tmp.delete();
        } catch (Exception e) {
            android.util.Log.e("AndroidWrt", "sms spool: " + e);
        }
    }

    @Override
    public void onReceive(Context ctx, Intent in) {
        if (!android.provider.Telephony.Sms.Intents.SMS_RECEIVED_ACTION.equals(in.getAction())) return;
        SmsMessage[] parts = android.provider.Telephony.Sms.Intents.getMessagesFromIntent(in);
        if (parts == null || parts.length == 0 || parts[0] == null) return;
        // One broadcast is one message: the framework has already joined the parts of a long one
        StringBuilder body = new StringBuilder();
        for (SmsMessage p : parts) {
            if (p != null && p.getDisplayMessageBody() != null) body.append(p.getDisplayMessageBody());
        }
        String from = parts[0].getDisplayOriginatingAddress();
        int subId = in.getIntExtra("android.telephony.extra.SUBSCRIPTION_INDEX", in.getIntExtra("subscription", -1));
        try {
            spool(ctx, "in", new JSONObject()
                    .put("from", from == null ? "" : from)
                    .put("body", body.toString())
                    .put("time", System.currentTimeMillis())
                    .put("sent", parts[0].getTimestampMillis()) // the service centre's time stamp
                    .put("subId", subId));
        } catch (Exception ignored) {
        }
        if (!("AndroidWrt".equals(from) && body.toString().startsWith(PROBE))) notify(ctx, from, body.toString());
    }

    /** A notification on the device itself; the lock screen shows only that a message came in */
    private static void notify(Context ctx, String from, String body) {
        NotificationManager nm = ctx.getSystemService(NotificationManager.class);
        nm.createNotificationChannel(new NotificationChannel(CHANNEL, ctx.getString(R.string.channel_sms), NotificationManager.IMPORTANCE_HIGH));
        PendingIntent open = PendingIntent.getActivity(ctx, 0,
                PanelActivity.open(ctx, "/network/sms").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE);
        Notification hidden = new Notification.Builder(ctx, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat)
                .setContentTitle(ctx.getString(R.string.sms_new))
                .build();
        Notification n = new Notification.Builder(ctx, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat)
                .setContentTitle(from)
                .setContentText(body)
                .setStyle(new Notification.BigTextStyle().bigText(body))
                .setCategory(Notification.CATEGORY_MESSAGE)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setPublicVersion(hidden)
                .setContentIntent(open)
                .setAutoCancel(true)
                .build();
        nm.notify(CHANNEL, (from == null ? "" : from).hashCode(), n); // one per sender: a newer message replaces the older one
    }
}
