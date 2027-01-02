package com.krrish1411.aerodrive

import android.content.Context
import android.security.keystore.KeyPermanentlyInvalidatedException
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
import java.util.UUID
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec

@CapacitorPlugin(name = "VaultBiometric")
class VaultBiometricPlugin : Plugin() {

    companion object {
        private const val ALLOWED = BiometricManager.Authenticators.BIOMETRIC_STRONG
    }

    private val pendingCall = AtomicReference<PluginCall?>(null)
    @Volatile private var activePromptRef = AtomicReference<BiometricPrompt?>(null)
    private val authGen = AtomicLong(0)

    override fun handleOnPause() {
        clearPendingAuth("paused")
        super.handleOnPause()
    }

    @PluginMethod
    fun isAvailable(call: PluginCall) {
        val bm = BiometricManager.from(context)
        val status = bm.canAuthenticate(ALLOWED)
        val prefs = context.getSharedPreferences(VaultBiometricKeyStore.PREFS_NAME, Context.MODE_PRIVATE)
        val hasSecret = prefs.contains(VaultBiometricKeyStore.PREF_BLOB_B64) &&
            prefs.contains(VaultBiometricKeyStore.PREF_IV_B64)
        call.resolve(JSObject().apply {
            put("available", status == BiometricManager.BIOMETRIC_SUCCESS)
            put("enrolled", hasSecret)
            put("status", status)
        })
    }

    @PluginMethod
    fun enrollSecret(call: PluginCall) {
        val secretB64 = call.getString("secret")
        if (secretB64.isNullOrBlank()) { call.reject("secret_required"); return }
        val act = activity as? FragmentActivity ?: run { call.reject("activity_unavailable"); return }
        if (pendingCall.get() != null) clearPendingAuth("superseded")
        val enrollGen = authGen.incrementAndGet()
        val secretBytes = try { Base64.decode(secretB64, Base64.NO_WRAP) } catch (_: Exception) {
            call.reject("invalid_base64_secret"); return
        }
        val appCtx = context.applicationContext
        val pendingAlias = "${VaultBiometricKeyStore.KEYSTORE_ALIAS}_${UUID.randomUUID()}"
        pendingCall.set(call)

        VaultBiometricKeyStore.ioExecutor.execute {
            val cipher = try {
                val freshKey = VaultBiometricKeyStore.createKeyStoreKey(pendingAlias)
                Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.ENCRYPT_MODE, freshKey) }
            } catch (e: Exception) {
                VaultBiometricKeyStore.deleteKeyStoreAlias(pendingAlias)
                VaultBiometricKeyStore.purgeOrphanedAliases(VaultBiometricKeyStore.activeAlias(appCtx))
                secretBytes.fill(0)
                if (pendingCall.compareAndSet(call, null)) call.reject("keystore_init_failed: ${e.message}", e)
                return@execute
            }

            act.runOnUiThread {
                if (pendingCall.get() !== call) {
                    VaultBiometricKeyStore.ioExecutor.execute {
                        VaultBiometricKeyStore.deleteKeyStoreAlias(pendingAlias)
                        VaultBiometricKeyStore.purgeOrphanedAliases(VaultBiometricKeyStore.activeAlias(appCtx))
                    }
                    secretBytes.fill(0)
                    return@runOnUiThread
                }
                lateinit var prompt: BiometricPrompt
                prompt = buildPrompt(act, object : BiometricPrompt.AuthenticationCallback() {
                    override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                        val active = pendingCall.getAndSet(null) ?: run {
                            VaultBiometricKeyStore.ioExecutor.execute {
                                VaultBiometricKeyStore.deleteKeyStoreAlias(pendingAlias)
                                VaultBiometricKeyStore.purgeOrphanedAliases(VaultBiometricKeyStore.activeAlias(appCtx))
                            }
                            secretBytes.fill(0)
                            activePromptRef.compareAndSet(prompt, null)
                            return
                        }
                        val encCipher = result.cryptoObject?.cipher
                        if (encCipher == null) {
                            secretBytes.fill(0)
                            activePromptRef.compareAndSet(prompt, null)
                            VaultBiometricKeyStore.ioExecutor.execute {
                                VaultBiometricKeyStore.deleteKeyStoreAlias(pendingAlias)
                                VaultBiometricKeyStore.purgeOrphanedAliases(VaultBiometricKeyStore.activeAlias(appCtx))
                            }
                            active.reject("enroll_failed: cipher_missing")
                            return
                        }
                        VaultBiometricKeyStore.ioExecutor.execute {
                            try {
                                val encrypted = encCipher.doFinal(secretBytes)
                                if (authGen.get() != enrollGen) {
                                    VaultBiometricKeyStore.deleteKeyStoreAlias(pendingAlias)
                                    active.reject("biometric_wiped")
                                    return@execute
                                }
                                val prefs = appCtx.getSharedPreferences(VaultBiometricKeyStore.PREFS_NAME, Context.MODE_PRIVATE)
                                val oldAlias = prefs.getString(VaultBiometricKeyStore.PREF_ACTIVE_ALIAS, VaultBiometricKeyStore.KEYSTORE_ALIAS)
                                    ?: VaultBiometricKeyStore.KEYSTORE_ALIAS
                                val saved = prefs.edit()
                                    .putString(VaultBiometricKeyStore.PREF_BLOB_B64, Base64.encodeToString(encrypted, Base64.NO_WRAP))
                                    .putString(VaultBiometricKeyStore.PREF_IV_B64, Base64.encodeToString(encCipher.iv, Base64.NO_WRAP))
                                    .putString(VaultBiometricKeyStore.PREF_ACTIVE_ALIAS, pendingAlias)
                                    .commit()
                                if (!saved) throw IllegalStateException("persist_failed")
                                if (authGen.get() != enrollGen) {
                                    VaultBiometricKeyStore.clearStoredSecret(appCtx)
                                    active.reject("biometric_wiped")
                                    return@execute
                                }
                                if (oldAlias != pendingAlias) VaultBiometricKeyStore.deleteKeyStoreAlias(oldAlias)
                                VaultBiometricKeyStore.purgeOrphanedAliases(pendingAlias)
                                active.resolve(JSObject().apply { put("enrolled", true) })
                            } catch (e: Exception) {
                                VaultBiometricKeyStore.deleteKeyStoreAlias(pendingAlias)
                                VaultBiometricKeyStore.purgeOrphanedAliases(VaultBiometricKeyStore.activeAlias(appCtx))
                                active.reject("enroll_failed: ${e.message}", e)
                            } finally {
                                secretBytes.fill(0)
                                activePromptRef.compareAndSet(prompt, null)
                            }
                        }
                    }

                    override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                        secretBytes.fill(0)
                        VaultBiometricKeyStore.ioExecutor.execute {
                            VaultBiometricKeyStore.deleteKeyStoreAlias(pendingAlias)
                            VaultBiometricKeyStore.purgeOrphanedAliases(VaultBiometricKeyStore.activeAlias(appCtx))
                        }
                        activePromptRef.compareAndSet(prompt, null)
                        if (!pendingCall.compareAndSet(call, null)) return
                        call.reject(errString.toString(), errorCode.toString())
                    }
                })
                activePromptRef.set(prompt)
                prompt.authenticate(
                    buildPromptInfo("Enable Biometric Unlock", "Confirm with biometrics to enroll"),
                    BiometricPrompt.CryptoObject(cipher)
                )
            }
        }
    }

    @PluginMethod
    fun unlockSecret(call: PluginCall) {
        val act = activity as? FragmentActivity ?: run { call.reject("activity_unavailable"); return }
        if (pendingCall.get() != null) clearPendingAuth("superseded")
        val appCtx = context.applicationContext
        val prefs = appCtx.getSharedPreferences(VaultBiometricKeyStore.PREFS_NAME, Context.MODE_PRIVATE)
        val blobB64 = prefs.getString(VaultBiometricKeyStore.PREF_BLOB_B64, null)
        val ivB64 = prefs.getString(VaultBiometricKeyStore.PREF_IV_B64, null)
        if (blobB64 == null || ivB64 == null) { call.reject("biometric_not_enrolled"); return }

        pendingCall.set(call)
        VaultBiometricKeyStore.ioExecutor.execute {
            val cipher = try {
                val key = VaultBiometricKeyStore.getKeyStoreKey(appCtx)
                if (VaultBiometricKeyStore.shouldClearOnMissingKey(key != null)) {
                    VaultBiometricKeyStore.clearStoredSecret(appCtx)
                    if (pendingCall.compareAndSet(call, null)) call.reject("biometric_invalidated")
                    return@execute
                }
                Cipher.getInstance("AES/GCM/NoPadding").apply {
                    init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, Base64.decode(ivB64, Base64.NO_WRAP)))
                }
            } catch (_: KeyPermanentlyInvalidatedException) {
                VaultBiometricKeyStore.clearStoredSecret(appCtx)
                if (pendingCall.compareAndSet(call, null)) call.reject("biometric_invalidated")
                return@execute
            } catch (e: Exception) {
                if (pendingCall.compareAndSet(call, null)) call.reject("keystore_decrypt_init_failed: ${e.message}", e)
                return@execute
            }

            act.runOnUiThread {
                if (pendingCall.get() !== call) return@runOnUiThread
                lateinit var prompt: BiometricPrompt
                prompt = buildPrompt(act, object : BiometricPrompt.AuthenticationCallback() {
                    override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                        val active = pendingCall.getAndSet(null) ?: run {
                            activePromptRef.compareAndSet(prompt, null)
                            return
                        }
                        try {
                            val decCipher = result.cryptoObject?.cipher ?: throw IllegalStateException("cipher_missing")
                            val raw = decCipher.doFinal(Base64.decode(blobB64, Base64.NO_WRAP))
                            val encoded = Base64.encodeToString(raw, Base64.NO_WRAP)
                            raw.fill(0)
                            active.resolve(JSObject().apply { put("secret", encoded) })
                        } catch (e: Exception) {
                            active.reject("unlock_failed: ${e.message}", e)
                        } finally {
                            activePromptRef.compareAndSet(prompt, null)
                        }
                    }

                    override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                        activePromptRef.compareAndSet(prompt, null)
                        if (!pendingCall.compareAndSet(call, null)) return
                        call.reject(errString.toString(), errorCode.toString())
                    }
                })
                activePromptRef.set(prompt)
                prompt.authenticate(
                    buildPromptInfo("Unlock AeroDrive Vault", "Verify fingerprint to unlock"),
                    BiometricPrompt.CryptoObject(cipher)
                )
            }
        }
    }

    @PluginMethod
    fun wipeBiometricSecret(call: PluginCall) {
        val appCtx = context.applicationContext
        authGen.incrementAndGet()
        val runClear = {
            clearPendingAuth("biometric_wiped")
            VaultBiometricKeyStore.ioExecutor.execute {
                VaultBiometricKeyStore.clearStoredSecret(appCtx)
                call.resolve(JSObject().apply { put("wiped", true) })
            }
        }
        val act = activity
        if (act != null) {
            act.runOnUiThread { runClear() }
        } else {
            ContextCompat.getMainExecutor(appCtx).execute { runClear() }
        }
    }

    private fun clearPendingAuth(reason: String) {
        val prompt = activePromptRef.getAndSet(null)
        if (prompt != null) {
            val act = activity
            if (act != null) {
                act.runOnUiThread { prompt.cancelAuthentication() }
            } else {
                ContextCompat.getMainExecutor(context.applicationContext).execute { prompt.cancelAuthentication() }
            }
        }
        pendingCall.getAndSet(null)?.reject(reason)
    }

    private fun buildPrompt(
        activity: FragmentActivity,
        callback: BiometricPrompt.AuthenticationCallback
    ): BiometricPrompt = BiometricPrompt(activity, ContextCompat.getMainExecutor(activity), callback)

    private fun buildPromptInfo(title: String, subtitle: String): BiometricPrompt.PromptInfo =
        BiometricPrompt.PromptInfo.Builder()
            .setTitle(title)
            .setSubtitle(subtitle)
            .setAllowedAuthenticators(ALLOWED)
            .setNegativeButtonText("Password")
            .build()
}
