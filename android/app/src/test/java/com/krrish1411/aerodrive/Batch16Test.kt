package com.krrish1411.aerodrive

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class Batch16Test {

    @Test
    fun safRegistryRejectsDuplicateJobIdAndRemovesByIdentity() {
        val jobId = "b16-test-dup-job"
        val first = SafTransferRegistry.ActiveUpload()
        val second = SafTransferRegistry.ActiveUpload()

        assertTrue(SafTransferRegistry.tryRegisterUpload(jobId, first))
        assertFalse(SafTransferRegistry.tryRegisterUpload(jobId, second))

        // Removing a different instance must not evict the registered entry.
        assertFalse(SafTransferRegistry.removeUpload(jobId, second))
        assertTrue(SafTransferRegistry.activeUploads[jobId] === first)

        assertTrue(SafTransferRegistry.removeUpload(jobId, first))
        assertTrue(SafTransferRegistry.tryRegisterUpload(jobId, second))
        assertTrue(SafTransferRegistry.removeUpload(jobId, second))
    }

    @Test
    fun safDownloadRegistryRejectsDuplicateJobIdAndRemovesByIdentity() {
        val jobId = "b16-test-dup-dl"
        val first = SafTransferRegistry.ActiveDownload()
        val second = SafTransferRegistry.ActiveDownload()

        assertTrue(SafTransferRegistry.tryRegisterDownload(jobId, first))
        assertFalse(SafTransferRegistry.tryRegisterDownload(jobId, second))
        assertFalse(SafTransferRegistry.removeDownload(jobId, second))
        assertTrue(SafTransferRegistry.activeDownloads[jobId] === first)
        assertTrue(SafTransferRegistry.removeDownload(jobId, first))
    }

    @Test
    fun externalMediaPortAndMimeValidation() {
        assertTrue(EngineBridgePlugin.isAllowedExternalMediaPort(18420, 18420))
        assertFalse(EngineBridgePlugin.isAllowedExternalMediaPort(18421, 18420))
        assertFalse(EngineBridgePlugin.isAllowedExternalMediaPort(18420, null))
        assertFalse(EngineBridgePlugin.isAllowedExternalMediaPort(-1, 18420))

        assertEquals("video/mp4", EngineBridgePlugin.normalizeExternalMediaMime("video/mp4"))
        assertEquals("audio/mpeg", EngineBridgePlugin.normalizeExternalMediaMime("AUDIO/MPEG"))
        assertEquals("video/*", EngineBridgePlugin.normalizeExternalMediaMime("text/html"))
        assertEquals("video/*", EngineBridgePlugin.normalizeExternalMediaMime("application/pdf"))
        assertEquals("video/*", EngineBridgePlugin.normalizeExternalMediaMime(""))
    }

    @Test
    fun vaultBiometricClearsOnMissingKey() {
        assertTrue(VaultBiometricKeyStore.shouldClearOnMissingKey(false))
        assertFalse(VaultBiometricKeyStore.shouldClearOnMissingKey(true))
    }

    @Test
    fun fgsStateChangedActionIsDefined() {
        assertEquals("com.krrish1411.aerodrive.FGS_STATE_CHANGED", AeroDriveService.ACTION_FGS_STATE_CHANGED)
        assertEquals("fgs_reason", AeroDriveService.EXTRA_FGS_REASON)
    }
}
