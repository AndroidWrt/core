// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.boot;

import org.androidwrt.core.R;
import org.androidwrt.core.util.Installer;
import org.androidwrt.core.util.Root;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.os.IBinder;
import android.util.Log;

/**
 * Brings AndroidWrt up: waits for root (SCRoot re-roots the device about a minute after every boot), installs the
 * payload and starts rebornd, then stops. A foreground service, so Android lets it run long enough after boot.
 *
 * Extras: reason = boot | update | manual. After an update the new binaries replace the old ones and rebornd restarts.
 */
public class StarterService extends Service {
    static final String TAG = "AndroidWrt";
    static final String EXTRA_REASON = "reason";
    private static final String CHANNEL = "status";
    private static final long ROOT_WAIT_MS = 15 * 60 * 1000L;
    private volatile Thread worker;

    public static void start(Context ctx, String reason) {
        Intent i = new Intent(ctx, StarterService.class).putExtra(EXTRA_REASON, reason);
        ctx.startForegroundService(i);
    }

    private Notification note(String text) {
        NotificationManager nm = getSystemService(NotificationManager.class);
        nm.createNotificationChannel(new NotificationChannel(CHANNEL, getString(R.string.channel), NotificationManager.IMPORTANCE_LOW));
        return new Notification.Builder(this, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat)
                .setContentTitle(getString(R.string.app_name))
                .setContentText(text)
                .setOngoing(true)
                .build();
    }

    private void update(String text) {
        getSystemService(NotificationManager.class).notify(1, note(text));
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        startForeground(1, note(getString(R.string.notif_waiting_root)));
        final String reason = intent != null && intent.getStringExtra(EXTRA_REASON) != null ? intent.getStringExtra(EXTRA_REASON) : "manual";
        if (worker != null && worker.isAlive()) {
            return START_NOT_STICKY; // already on it
        }
        worker = new Thread(() -> {
            long end = System.currentTimeMillis() + ROOT_WAIT_MS;
            boolean root = Root.available();
            while (!root && "boot".equals(reason) && System.currentTimeMillis() < end) {
                try {
                    Thread.sleep(10_000);
                } catch (InterruptedException e) {
                    break;
                }
                root = Root.available();
            }
            if (!root) {
                Log.w(TAG, "no root, not starting (" + reason + ")");
                getSystemService(NotificationManager.class).notify(2, note(getString(R.string.notif_no_root)));
                stopSelf();
                return;
            }
            update(getString(R.string.notif_starting));
            try {
                Root.Result r = Installer.installAndStart(this, "manual".equals(reason));
                Log.i(TAG, "start (" + reason + "): " + r.code + " " + r.output);
                if (r.code != 0) {
                    getSystemService(NotificationManager.class).notify(2, note(getString(R.string.notif_failed, r.output)));
                }
            } catch (Exception e) {
                Log.e(TAG, "start failed", e);
                getSystemService(NotificationManager.class).notify(2, note(getString(R.string.notif_failed, e.toString())));
            }
            stopSelf();
        }, "awrt-starter");
        worker.start();
        return START_NOT_STICKY;
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }
}
