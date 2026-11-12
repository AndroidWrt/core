// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.boot;

import org.androidwrt.core.R;
import org.androidwrt.core.ui.PanelActivity;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/**
 * Data plan alerts from rebornd (reborn/cellular.go), shown as notifications on the device itself. Not exported:
 * rebornd sends it as root, which Android lets through to a private receiver.
 *
 * <pre>am broadcast -n org.androidwrt.core/.boot.AlertReceiver --es kind data_warn|data_limit|data_cut --es sim NAME --el used B --el limit B</pre>
 *
 * The text is localized here, in the device's language.
 */
public class AlertReceiver extends BroadcastReceiver {
    private static final String CHANNEL = "alerts";

    /** Binary units like the panel (Android's Formatter uses powers of 1000, so the same limit would read differently) */
    static String size(long b) {
        if (b < 1024) return b + " B";
        String[] units = {"KiB", "MiB", "GiB", "TiB"};
        double v = b;
        int i = -1;
        while (v >= 1024 && i < units.length - 1) {
            v /= 1024;
            i++;
        }
        return String.format(java.util.Locale.ROOT, v < 10 ? "%.2f %s" : v < 100 ? "%.1f %s" : "%.0f %s", v, units[i]);
    }

    @Override
    public void onReceive(Context ctx, Intent in) {
        String kind = in.getStringExtra("kind");
        String sim = in.getStringExtra("sim");
        String used = size(in.getLongExtra("used", 0));
        String limit = size(in.getLongExtra("limit", 0));
        int title;
        if ("data_warn".equals(kind)) title = R.string.alert_data_warn;
        else if ("data_limit".equals(kind)) title = R.string.alert_data_limit;
        else if ("data_cut".equals(kind)) title = R.string.alert_data_cut;
        else return;

        NotificationManager nm = ctx.getSystemService(NotificationManager.class);
        nm.createNotificationChannel(new NotificationChannel(CHANNEL, ctx.getString(R.string.channel_alerts), NotificationManager.IMPORTANCE_HIGH));
        PendingIntent open = PendingIntent.getActivity(ctx, 0,
                PanelActivity.open(ctx, "/network/cellular").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE);
        String text = ctx.getString(R.string.alert_data_text, sim == null ? "" : sim, used, limit);
        Notification n = new Notification.Builder(ctx, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat)
                .setContentTitle(ctx.getString(title))
                .setContentText(text)
                .setStyle(new Notification.BigTextStyle().bigText(text))
                .setContentIntent(open)
                .setAutoCancel(true)
                .build();
        nm.notify(CHANNEL, kind.hashCode(), n); // one per kind: a newer warning replaces the older one
    }
}
