package com.krrish1411.aerodrive

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.security.KeyStore
import java.util.concurrent.Executors
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey

internal object VaultBiometricKeyStore {
    const val KEYSTORE_ALIAS = "aerodrive_vault_bio_key_v1"
    const val PREF_ACTIVE_ALIAS = "vault_bio_active_alias"
    const val PREFS_NAME = "aerodrive_vault_bio_prefs"
    const val PREF_BLOB_B64 = "encrypted_master_key_b64"
    const val PREF_IV_B64 = "encrypted_master_key_iv_b64"

    val ioExecutor = Executors.newSingleThreadExecutor()

    fun activeAlias(context: Context): String =
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            .getString(PREF_ACTIVE_ALIAS, KEYSTORE_ALIAS) ?: KEYSTORE_ALIAS

    fun getKeyStoreKey(context: Context): SecretKey? {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        return ks.getKey(activeAlias(context), null) as? SecretKey
    }

    fun createKeyStoreKey(alias: String): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        if (ks.containsAlias(alias)) {
            ks.deleteEntry(alias)
        }
        val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        val spec = KeyGenParameterSpec.Builder(
            alias,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
        )
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .setUserAuthenticationRequired(true)
            .setInvalidatedByBiometricEnrollment(true)
            .build()
        gen.init(spec)
        return gen.generateKey()
    }

    fun deleteKeyStoreAlias(alias: String) {
        try {
            val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
            if (ks.containsAlias(alias)) ks.deleteEntry(alias)
        } catch (_: Exception) {
            // KeyStore entry already absent or unavailable.
        }
    }

    fun purgeOrphanedAliases(keepAlias: String?) {
        try {
            val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
            val aliases = ks.aliases()
            val toDelete = mutableListOf<String>()
            while (aliases.hasMoreElements()) {
                val a = aliases.nextElement()
                if (a.startsWith("${KEYSTORE_ALIAS}_") && a != keepAlias) {
                    toDelete.add(a)
                }
            }
            for (a in toDelete) {
                try { ks.deleteEntry(a) } catch (_: Exception) {}
            }
        } catch (_: Exception) {
            // KeyStore unavailable.
        }
    }

    fun clearStoredSecret(context: Context) {
        val alias = activeAlias(context)
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).edit().clear().commit()
        deleteKeyStoreAlias(alias)
        if (alias != KEYSTORE_ALIAS) deleteKeyStoreAlias(KEYSTORE_ALIAS)
        purgeOrphanedAliases(null)
    }

    fun shouldClearOnMissingKey(keyPresent: Boolean): Boolean = !keyPresent
}
