package com.krrish1411.aerodrive;

import android.os.Bundle;
import androidx.activity.OnBackPressedCallback;
import androidx.core.view.ViewCompat;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsCompat;
import androidx.core.view.WindowInsetsControllerCompat;
import com.getcapacitor.BridgeActivity;

public class MainActivity extends BridgeActivity {
    private int lastImeCssPx = -1;

    @Override
    public void onCreate(Bundle savedInstanceState) {
        registerPlugin(EngineBridgePlugin.class);
        registerPlugin(VaultBiometricPlugin.class);
        registerPlugin(SafTransferPlugin.class);
        super.onCreate(savedInstanceState);
        WindowCompat.setDecorFitsSystemWindows(getWindow(), false);
        applySystemBarAppearance(true);
        if (getBridge() != null && getBridge().getWebView() != null) {
            getBridge().getWebView().getSettings().setMediaPlaybackRequiresUserGesture(false);
        }
        android.view.View contentView = findViewById(android.R.id.content);
        if (contentView != null) {
            ViewCompat.setOnApplyWindowInsetsListener(contentView, (view, insets) -> {
                int imeBottom = insets.getInsets(WindowInsetsCompat.Type.ime()).bottom;
                int navBottom = insets.getInsets(WindowInsetsCompat.Type.navigationBars()).bottom;
                float density = getResources().getDisplayMetrics().density;
                int imeCssPx = Math.round(Math.max(0, imeBottom - navBottom) / Math.max(1f, density));
                if (imeCssPx != lastImeCssPx && getBridge() != null && getBridge().getWebView() != null) {
                    lastImeCssPx = imeCssPx;
                    String js = "window.__aeroNativeKbInset=true;document.documentElement.style.setProperty('--aero-kb-inset','" + imeCssPx + "px')";
                    getBridge().getWebView().post(() -> getBridge().getWebView().evaluateJavascript(js, null));
                }
                return ViewCompat.onApplyWindowInsets(view, insets);
            });
        }
        getOnBackPressedDispatcher().addCallback(this, new OnBackPressedCallback(true) {
            @Override
            public void handleOnBackPressed() {
                if (getBridge() != null) {
                    getBridge().triggerWindowJSEvent("aerodriveBackButton");
                } else {
                    finish();
                }
            }
        });
    }

    public void applySystemBarAppearance(boolean isDark) {
        WindowInsetsControllerCompat controller =
            WindowCompat.getInsetsController(getWindow(), getWindow().getDecorView());
        if (controller != null) {
            controller.setAppearanceLightStatusBars(!isDark);
            controller.setAppearanceLightNavigationBars(!isDark);
        }
    }
}
