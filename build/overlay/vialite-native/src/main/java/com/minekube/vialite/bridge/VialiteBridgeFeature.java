package com.minekube.vialite.bridge;

import org.graalvm.nativeimage.hosted.Feature;
import org.graalvm.nativeimage.hosted.RuntimeReflection;
import org.graalvm.nativeimage.hosted.RuntimeClassInitialization;

public final class VialiteBridgeFeature implements Feature {
    @Override
    public void beforeAnalysis(BeforeAnalysisAccess access) {
        RuntimeClassInitialization.initializeAtRunTime(VialiteBridge.class);
        Class<?> viaProxyClass = access.findClassByName("net.raphimc.viaproxy.ViaProxy");
        if (viaProxyClass != null) {
            try {
                RuntimeReflection.register(viaProxyClass.getDeclaredField("CWD"));
                RuntimeReflection.register(viaProxyClass.getDeclaredField("PLUGIN_MANAGER"));
                RuntimeReflection.register(viaProxyClass.getDeclaredField("SAVE_MANAGER"));
                RuntimeReflection.register(viaProxyClass.getDeclaredField("CONFIG"));
                RuntimeReflection.register(viaProxyClass.getDeclaredMethod("loadNetty"));
            } catch (ReflectiveOperationException e) {
                throw new IllegalStateException("Failed to register ViaProxy reflection metadata", e);
            }
        }
        registerAll(access.findClassByName("com.minekube.vialite.bridge.VialiteBridge$NativeConfig"));
        registerAll(access.findClassByName("com.minekube.vialite.bridge.VialiteBridge$NativeBackend"));
        registerAll(access.findClassByName("com.minekube.vialite.bridge.VialiteBridge$RouteEventHandler"));
        registerAll(access.findClassByName("com.minekube.vialite.bridge.VialiteBridge$BackendRoute"));
        // ViaProxyConfig is reflection-heavy (optconfig indexes @Option fields/methods of
        // the config class and of every @Section class). Since ViaProxy 3.5.0 the config
        // is split into nested section classes (Frontend, Proxy, Backend, Advanced and
        // their own sections), and optconfig instantiates the migrator from the @Migrator
        // annotation, so every declared nested type needs reflection metadata - not just
        // the outer class it used to be.
        registerConfigClass(access.findClassByName("net.raphimc.viaproxy.protocoltranslator.viaproxy.ViaProxyConfig"));
        registerAll(access.findClassByName("net.raphimc.viaproxy.util.config.AccountTypeSerializer"));
        registerAll(access.findClassByName("net.raphimc.viaproxy.util.config.BackendAddressTypeSerializer"));
        registerAll(access.findClassByName("net.raphimc.viaproxy.util.config.ProtocolVersionTypeSerializer"));
        registerAll(access.findClassByName("net.raphimc.viaproxy.util.config.ProxyTypeSerializer"));
        registerAll(access.findClassByName("net.raphimc.viaproxy.util.config.SocketAddressTypeSerializer"));
        registerAll(access.findClassByName("com.viaversion.viaversion.protocols.v1_12_2to1_13.data.RecipeData$Recipe"));
    }

    /**
     * Registers a config class and, recursively, every nested section class it declares.
     */
    private static void registerConfigClass(Class<?> type) {
        if (type == null) {
            return;
        }
        registerAll(type);
        for (Class<?> nested : type.getDeclaredClasses()) {
            registerConfigClass(nested);
        }
    }

    private static void registerAll(Class<?> type) {
        if (type == null) {
            return;
        }
        RuntimeReflection.register(type);
        RuntimeReflection.register(type.getDeclaredConstructors());
        RuntimeReflection.register(type.getDeclaredFields());
        RuntimeReflection.register(type.getDeclaredMethods());
    }
}
