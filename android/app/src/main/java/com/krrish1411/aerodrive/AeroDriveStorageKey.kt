package com.krrish1411.aerodrive

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import android.util.Log
import java.security.GeneralSecurityException
import java.security.KeyStore
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

internal object AeroDriveStorageKey {
    private const val KEYSTORE_ALIAS = "aerodrive_engine_storage_key_v1"
    private const val PREFS_NAME = "aerodrive_engine_prefs"
    private const val PREF_WRAPPED_KEY = "wrapped_storage_key_b64"
    private const val PREF_WRAPPED_IV = "wrapped_storage_iv_b64"

    fun loadOrCreateStorageKeyB64(context: Context): String {
        val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        val wrappedB64 = prefs.getString(PREF_WRAPPED_KEY, null)
        val ivB64 = prefs.getString(PREF_WRAPPED_IV, null)
        val masterKey = getOrCreateKeyStoreKey()

        if (wrappedB64 != null && ivB64 != null) {
            return try {
                val cipher = Cipher.getInstance("AES/GCM/NoPadding")
                val spec = GCMParameterSpec(128, Base64.decode(ivB64, Base64.NO_WRAP))
                cipher.init(Cipher.DECRYPT_MODE, masterKey, spec)
                val raw = cipher.doFinal(Base64.decode(wrappedB64, Base64.NO_WRAP))
                try {
                    Base64.encodeToString(raw, Base64.NO_WRAP)
                } finally {
                    raw.fill(0)
                }
            } catch (e: GeneralSecurityException) {
                Log.w("AeroDriveStorageKey", "KeyStore decryption failed; local encrypted state reset may be required")
                throw IllegalStateException("keystore_decrypt_failed_reset_required", e)
            }
        }

        val raw = ByteArray(32).also { SecureRandom().nextBytes(it) }
        return try {
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            cipher.init(Cipher.ENCRYPT_MODE, masterKey)
            val encrypted = cipher.doFinal(raw)
            val saved = prefs.edit()
                .putString(PREF_WRAPPED_KEY, Base64.encodeToString(encrypted, Base64.NO_WRAP))
                .putString(PREF_WRAPPED_IV, Base64.encodeToString(cipher.iv, Base64.NO_WRAP))
                .commit()
            if (!saved) {
                throw IllegalStateException("storage_key_persist_failed")
            }
            Base64.encodeToString(raw, Base64.NO_WRAP)
        } finally {
            raw.fill(0)
        }
    }

    private fun getOrCreateKeyStoreKey(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val existing = ks.getKey(KEYSTORE_ALIAS, null) as? SecretKey
        if (existing != null) return existing
        val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        val spec = KeyGenParameterSpec.Builder(
            KEYSTORE_ALIAS,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
        )
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build()
        gen.init(spec)
        return gen.generateKey()
    }
}
