package com.krrish1411.aerodrive

import org.junit.Assert.assertEquals
import org.junit.Test

class AeroDriveServiceTimeoutTest {
    @Test
    fun actionConstantAndReasonMappingMatchContract() {
        assertEquals("com.krrish1411.aerodrive.FGS_TIMEOUT", AeroDriveService.ACTION_FGS_TIMEOUT)
        assertEquals("reason", AeroDriveService.EXTRA_TIMEOUT_REASON)
        assertEquals("fgs_timeout", AeroDriveServiceNotifications.fgsTimeoutReason(null))
        assertEquals("fgs_timeout", AeroDriveServiceNotifications.fgsTimeoutReason(""))
        assertEquals("custom_timeout", AeroDriveServiceNotifications.fgsTimeoutReason("custom_timeout"))
    }
}
