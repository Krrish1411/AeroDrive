package com.krrish1411.aerodrive

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import android.util.Base64
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricPrompt
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import com.getcapacitor.JSObject
import com.getcapacitor.Plugin
import com.getcapacitor.PluginCall
import com.getcapacitor.PluginMethod
import com.getcapacitor.annotation.CapacitorPlugin
import java.security.KeyStore
import java.util.concurrent.atomic.AtomicReference
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

@CapacitorPlugin(name = "VaultBiometric")
class VaultBiometricPlugin : Plugin() {

    companion object {
        private const val KEYSTORE_ALIAS = "aerodrive_vault_bio_key_v1"
        private const val PREF_ACTIVE_ALIAS = "vault_bio_active_alias"
        private const val PREFS_NAME = "aerodrive_vault_bio_prefs"
        private const val PREF_BLOB_B64 = "encrypted_master_key_b64"
        private const val PREF_IV_B64 = "encrypted_master_key_iv_b64"
        private const val ALLOWED = BiometricManager.Authenticators.BIOMETRIC_STRONG
    }

    private val pendingCall = AtomicReference<PluginCall?>(null)
    private var activePrompt: BiometricPrompt? = null

    override fun handleOnPause() {
        clearPendingAuth("paused")
        super.handleOnPause()
    }

    @PluginMethod
    fun isAvailable(call: PluginCall) {
        val bm = BiometricManager.from(context)
        val status = bm.canAuthenticate(ALLOWED)
        val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        val hasSecret = prefs.contains(PREF_BLOB_B64) && prefs.contains(PREF_IV_B64)
        call.resolve(JSObject().apply {
            put("available", status == BiometricManager.BIOMETRIC_SUCCESS)
            put("enrolled", hasSecret)
            put("status", status)
        })
    }

    @PluginMethod
    fun enrollSecret(call: PluginCall) {
        val secretB64 = call.getString("secret")
        if (secretB64.isNullOrBlank()) {
            call.reject("secret_required")
            return
        }
        val act = activity as? FragmentActivity
        if (act == null) {
            call.reject("activity_unavailable")
            return
        }
        if (pendingCall.get() != null) {
            clearPendingAuth("superseded")
        }
        val secretBytes = try {
            Base64.decode(secretB64, Base64.NO_WRAP)
        } catch (_: Exception) {
            call.reject("invalid_base64_secret")
            return
        }
        val pendingAlias = "${KEYSTORE_ALIAS}_${System.currentTimeMillis()}"
        val cipher = try {
            val freshKey = createKeyStoreKey(pendingAlias)
            Cipher.getInstance("AES/GCM/NoPadding").apply {
                init(Cipher.ENCRYPT_MODE, freshKey)
            }
        } catch (e: Exception) {
            deleteKeyStoreAlias(pendingAlias)
            secretBytes.fill(0)
            call.reject("keystore_init_failed: ${e.message}", e)
            return
        }

        pendingCall.set(call)
        act.runOnUiThread {
            if (pendingCall.get() !== call) {
                deleteKeyStoreAlias(pendingAlias)
                secretBytes.fill(0)
                return@runOnUiThread
            }
            val prompt = buildPrompt(act, object : BiometricPrompt.AuthenticationCallback() {
                override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                    val active = pendingCall.getAndSet(null) ?: run {
                        deleteKeyStoreAlias(pendingAlias)
                        secretBytes.fill(0)
                        return
                    }
                    try {
                        val encCipher = result.cryptoObject?.cipher ?: throw IllegalStateException("cipher_missing")
                        val encrypted = encCipher.doFinal(secretBytes)
                        val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
                        val oldAlias = prefs.getString(PREF_ACTIVE_ALIAS, KEYSTORE_ALIAS) ?: KEYSTORE_ALIAS
                        val saved = prefs.edit()
                            .putString(PREF_BLOB_B64, Base64.encodeToString(encrypted, Base64.NO_WRAP))
                            .putString(PREF_IV_B64, Base64.encodeToString(encCipher.iv, Base64.NO_WRAP))
                            .putString(PREF_ACTIVE_ALIAS, pendingAlias)
                            .commit()
                        if (!saved) throw IllegalStateException("persist_failed")
                        if (oldAlias != pendingAlias) {
                            deleteKeyStoreAlias(oldAlias)
                        }
                        active.resolve(JSObject().apply { put("enrolled", true) })
                    } catch (e: Exception) {
                        deleteKeyStoreAlias(pendingAlias)
                        active.reject("enroll_failed: ${e.message}", e)
                    } finally {
                        secretBytes.fill(0)
                        activePrompt = null
                    }
                }

                override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                    deleteKeyStoreAlias(pendingAlias)
                    secretBytes.fill(0)
                    if (!pendingCall.compareAndSet(call, null)) return
                    activePrompt = null
                    call.reject(errString.toString(), errorCode.toString())
                }
            })
            activePrompt = prompt
            prompt.authenticate(buildPromptInfo("Enable Biometric Unlock", "Confirm with biometrics to enroll"), BiometricPrompt.CryptoObject(cipher))
        }
    }

    @PluginMethod
    fun unlockSecret(call: PluginCall) {
        val act = activity as? FragmentActivity
        if (act == null) {
            call.reject("activity_unavailable")
            return
        }
        if (pendingCall.get() != null) {
            clearPendingAuth("superseded")
        }
        val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        val blobB64 = prefs.getString(PREF_BLOB_B64, null)
        val ivB64 = prefs.getString(PREF_IV_B64, null)
        if (blobB64 == null || ivB64 == null) {
            call.reject("biometric_not_enrolled")
            return
        }

        val cipher = try {
            val key = getKeyStoreKey() ?: throw IllegalStateException("key_missing")
            Cipher.getInstance("AES/GCM/NoPadding").apply {
                init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, Base64.decode(ivB64, Base64.NO_WRAP)))
            }
        } catch (_: KeyPermanentlyInvalidatedException) {
            clearStoredSecret()
            call.reject("biometric_invalidated")
            return
        } catch (e: Exception) {
            call.reject("keystore_decrypt_init_failed: ${e.message}", e)
            return
        }

        pendingCall.set(call)
        act.runOnUiThread {
            if (pendingCall.get() !== call) {
                return@runOnUiThread
            }
            val prompt = buildPrompt(act, object : BiometricPrompt.AuthenticationCallback() {
                override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                    val active = pendingCall.getAndSet(null) ?: return
                    try {
                        val decCipher = result.cryptoObject?.cipher ?: throw IllegalStateException("cipher_missing")
                        val raw = decCipher.doFinal(Base64.decode(blobB64, Base64.NO_WRAP))
                        val encoded = Base64.encodeToString(raw, Base64.NO_WRAP)
                        raw.fill(0)
                        active.resolve(JSObject().apply { put("secret", encoded) })
                    } catch (e: Exception) {
                        active.reject("unlock_failed: ${e.message}", e)
                    } finally {
                        activePrompt = null
                    }
                }

                override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                    if (!pendingCall.compareAndSet(call, null)) return
                    activePrompt = null
                    call.reject(errString.toString(), errorCode.toString())
                }
            })
            activePrompt = prompt
            prompt.authenticate(buildPromptInfo("Unlock AeroDrive Vault", "Verify fingerprint to unlock"), BiometricPrompt.CryptoObject(cipher))
        }
    }

    @PluginMethod
    fun wipeBiometricSecret(call: PluginCall) {
        clearStoredSecret()
        call.resolve(JSObject().apply { put("wiped", true) })
    }

    private fun clearPendingAuth(reason: String) {
        activePrompt?.cancelAuthentication()
        activePrompt = null
        pendingCall.getAndSet(null)?.reject(reason)
    }

    private fun buildPrompt(
        activity: FragmentActivity,
        callback: BiometricPrompt.AuthenticationCallback
    ): BiometricPrompt = BiometricPrompt(activity, ContextCompat.getMainExecutor(activity), callback)

    private fun buildPromptInfo(title: String, subtitle: String): BiometricPrompt.PromptInfo {
        return BiometricPrompt.PromptInfo.Builder()
            .setTitle(title)
            .setSubtitle(subtitle)
            .setAllowedAuthenticators(ALLOWED)
            .setNegativeButtonText("Password")
            .build()
    }

    private fun activeAlias(): String =
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            .getString(PREF_ACTIVE_ALIAS, KEYSTORE_ALIAS) ?: KEYSTORE_ALIAS

    private fun getKeyStoreKey(): SecretKey? {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        return ks.getKey(activeAlias(), null) as? SecretKey
    }

    private fun createKeyStoreKey(alias: String): SecretKey {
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

    private fun deleteKeyStoreAlias(alias: String) {
        try {
            val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
            if (ks.containsAlias(alias)) ks.deleteEntry(alias)
        } catch (_: Exception) {
            // KeyStore entry already absent or unavailable.
        }
    }

    private fun purgeOrphanedAliases(keepAlias: String?) {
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

    private fun clearStoredSecret() {
        val alias = activeAlias()
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).edit().clear().commit()
        deleteKeyStoreAlias(alias)
        if (alias != KEYSTORE_ALIAS) deleteKeyStoreAlias(KEYSTORE_ALIAS)
        purgeOrphanedAliases(null)
    }
}
