// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package org.androidwrt.core.util;

import org.json.JSONObject;

import java.lang.reflect.Field;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.lang.reflect.Modifier;

/**
 * Reflection on framework internals, for the patches that run inside system processes (SmsPatch). Those processes
 * are exempt from the hidden API checks (the platform-signed phone process).
 */
public final class Hidden {
    private Hidden() {}

    public static Field field(Class<?> c, String name) throws NoSuchFieldException {
        for (Class<?> k = c; k != null; k = k.getSuperclass()) {
            try {
                Field f = k.getDeclaredField(name);
                f.setAccessible(true);
                return f;
            } catch (NoSuchFieldException ignored) {
                // declared further up
            }
        }
        throw new NoSuchFieldException(c.getName() + "." + name);
    }

    public static Object get(Object o, String name) throws ReflectiveOperationException {
        return field(o.getClass(), name).get(o);
    }

    public static void set(Object o, String name, Object value) throws ReflectiveOperationException {
        field(o.getClass(), name).set(o, value);
    }

    public static Object call(Object o, String name, Object... args) throws ReflectiveOperationException {
        return invoke(o.getClass(), o, name, args);
    }

    public static Object callStatic(String className, String name, Object... args) throws ReflectiveOperationException {
        return invoke(Class.forName(className), null, name, args);
    }

    /** The method with that name whose parameters take the arguments, declared on the class or further up */
    private static Object invoke(Class<?> c, Object target, String name, Object[] args) throws ReflectiveOperationException {
        for (Class<?> k = c; k != null; k = k.getSuperclass()) {
            for (Method m : k.getDeclaredMethods()) {
                if (!m.getName().equals(name) || !fits(m.getParameterTypes(), args)
                        || (target == null) != Modifier.isStatic(m.getModifiers())) continue;
                m.setAccessible(true);
                try {
                    return m.invoke(target, args);
                } catch (InvocationTargetException e) {
                    Throwable cause = e.getCause();
                    if (cause instanceof RuntimeException) throw (RuntimeException) cause;
                    if (cause instanceof Error) throw (Error) cause;
                    throw e;
                }
            }
        }
        throw new NoSuchMethodException(c.getName() + "." + name);
    }

    private static boolean fits(Class<?>[] types, Object[] args) {
        if (types.length != args.length) return false;
        for (int i = 0; i < types.length; i++) {
            Class<?> t = types[i];
            if (args[i] == null) {
                if (t.isPrimitive()) return false;
            } else if (!box(t).isInstance(args[i])) {
                return false;
            }
        }
        return true;
    }

    private static Class<?> box(Class<?> t) {
        if (!t.isPrimitive()) return t;
        if (t == boolean.class) return Boolean.class;
        if (t == int.class) return Integer.class;
        if (t == long.class) return Long.class;
        if (t == short.class) return Short.class;
        if (t == byte.class) return Byte.class;
        if (t == char.class) return Character.class;
        if (t == float.class) return Float.class;
        return Double.class;
    }

    /** The reply of a patch, in the helper's format (reborn/agent.go): {"ok":true,"result":…} or {"ok":false,…} */
    public static String reply(Object result, Throwable error) {
        JSONObject out = new JSONObject();
        try {
            if (error == null) {
                out.put("ok", true).put("result", result);
            } else {
                out.put("ok", false).put("error", "patch_failed").put("detail", String.valueOf(error));
            }
        } catch (Exception ignored) {
            // org.json only throws for non-finite numbers
        }
        return out.toString();
    }
}
