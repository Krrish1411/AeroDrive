package com.krrish1411.aerodrive;

import android.os.Bundle;
import com.getcapacitor.BridgeActivity;

public class MainActivity extends BridgeActivity {
    @Override
    public void onCreate(Bundle savedInstanceState) {
        registerPlugin(EngineBridgePlugin.class);
        registerPlugin(VaultBiometricPlugin.class);
        registerPlugin(SafTransferPlugin.class);
        super.onCreate(savedInstanceState);
    }
}
