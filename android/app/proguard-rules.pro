# AeroDrive Release R8 / ProGuard Rules
-keep @com.getcapacitor.annotation.CapacitorPlugin class * { *; }
-keepclassmembers class * { @com.getcapacitor.PluginMethod <methods>; }
-keep class com.getcapacitor.** { *; }
-keep class com.krrish1411.aerodrive.**Plugin { *; }
-keep class androidx.biometric.** { *; }
-keepclassmembers class * { @com.getcapacitor.annotation.ActivityCallback <methods>; }
-keepclassmembers class * { @com.getcapacitor.annotation.PermissionCallback <methods>; }
-keep class com.krrish1411.aerodrive.AeroDriveService { *; }
-keep class com.krrish1411.aerodrive.**Receiver { *; }
