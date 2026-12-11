package org.gnss.tracking

import android.Manifest
import android.graphics.Insets
import android.location.LocationManager
import android.os.Looper
import android.view.View
import android.view.ViewGroup
import android.view.WindowInsets
import android.widget.Button
import android.widget.TextView
import androidx.test.core.app.ApplicationProvider
import kotlinx.coroutines.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.time.Duration
import java.util.TimeZone

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], application = TrackingApp::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class StateCaptureAuditTest {
    @Test fun dayStates() = captureStates(false)
    @Test fun nightStates() = captureStates(true)

    private fun captureStates(night: Boolean) = runBlocking {
        TimeZone.setDefault(TimeZone.getTimeZone("UTC"))
        val app = ApplicationProvider.getApplicationContext<TrackingApp>()
        app.getSharedPreferences("appearance", 0).edit().putBoolean("night", night).commit()
        val now = System.currentTimeMillis()
        val receiptAt = utc(now + 1000)
        val operatorAt = utc(now + 2000)
        val observation = withContext(Dispatchers.IO) {
            app.repository.settings("A-07", "Alpha Patrol", "http://10.0.2.2:19082", 10, false)
            app.repository.snapshot(now,
                Fix(utc(now), 0, 28.6, 77.2, 3.0, null, null, null, null), Health(gnss_status = "fix"))
        }
        shadowOf(app).grantPermissions(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.POST_NOTIFICATIONS)
        RuntimeEnvironment.setQualifiers("w360dp-h800dp-port-xhdpi")
        val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
        try {
            val a = controller.get()
            shadowOf(a.getSystemService(LocationManager::class.java)).setProviderEnabled(LocationManager.GPS_PROVIDER,true)
            val content = a.findViewById<ViewGroup>(android.R.id.content)
            val root = content.getChildAt(0) as ViewGroup
            val capture = VisualCapture("issue119-" + if (night) "night" else "day")
            root.dispatchApplyWindowInsets(WindowInsets.Builder()
                .setInsets(WindowInsets.Type.systemBars(), Insets.of(0,48,0,48)).build())
            fun texts() = nativeViews(content).filter { it.isShown }.filterIsInstance<TextView>().map { it.text.toString() }
            suspend fun until(phrase: String) = withTimeout(15000) {
                while (texts().none { phrase in it }) {
                    shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(40)); delay(25)
                }
                repeat(6) { shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(40));delay(25) }
            }
            fun shot(name: String) {
                content.measure(View.MeasureSpec.makeMeasureSpec(720,View.MeasureSpec.EXACTLY),
                    View.MeasureSpec.makeMeasureSpec(1600,View.MeasureSpec.EXACTLY))
                content.layout(0,0,720,1600)
                capture.write(name, content)
            }
            val reachable = Sender::class.java.getDeclaredField("commandReachable").apply { isAccessible = true }
            fun reach(value:Boolean?) = reachable.set(app.sender,value)
            val battery = Health(battery_percent = 100, charging = false)
            val fixed = Operational(tracking=true,gnss="fix",accuracy=3.0,ageMillis=1000,health=battery)
            reach(null)
            app.operational.value=Operational(tracking=true,health=battery)
            until("Unavailable"); shot("tracking-nofix")
            reach(false)
            app.operational.value=fixed
            until("Fresh"); shot("tracking-pending")
            app.operational.value=fixed.copy(gnss="stale",ageMillis=42000)
            until("Stale"); shot("tracking-stale")
            reach(true)
            withContext(Dispatchers.IO) {
                app.repository.dao.updateRow(observation.copy(deliveredAt=receiptAt))
                app.repository.edit { it.copy(lastAck=receiptAt) }
            }
            app.operational.value=fixed.copy(ageMillis=2000)
            until("Reachable"); until("Last ACK"); shot("tracking-delivered")
            reach(false)
            withContext(Dispatchers.IO) {
                app.repository.dao.updateRow(observation.copy(quarantined=true))
                app.repository.edit { it.copy(deliveryPaused=true) }
            }
            app.operational.value=fixed
            until("Delivery needs attention"); shot("tracking-blocked")
            withContext(Dispatchers.IO) {
                app.repository.dao.updateRow(observation.copy(deliveredAt=receiptAt))
                app.repository.edit { it.copy(deliveryPaused=false) }
            }
            val sos=withContext(Dispatchers.IO) {
                app.repository.saveSos(Protocol.newId(),now,now,null,battery).row
            }
            until("Waiting until Command receives the SOS"); shot("tracking-sos-pending")
            reach(true)
            withContext(Dispatchers.IO) {
                app.repository.dao.updateRow(sos.copy(deliveredAt=receiptAt))
            }
            until("Not shown on this phone"); shot("tracking-sos-unenrolled")
            withContext(Dispatchers.IO) {
                app.repository.edit { it.copy(controlAuthority=Protocol.newId(),controlEnrollment=Protocol.newId()) }
            }
            until("Not yet"); shot("tracking-sos-received")
            withContext(Dispatchers.IO) {
                val state=app.repository.state()
                app.repository.dao.insertCommand(CommandRecord(
                    Protocol.newId(), state.controlAuthority!!, state.deviceId, state.controlEnrollment!!,
                    SosAcknowledgement.OPERATION, 1, now, state="applied", attempted=true,
                    reason="Operator acknowledgement recorded on this phone",
                    effective="Operator acknowledged at $operatorAt",
                    requested="event_id=${sos.messageId}; acknowledged_at=$operatorAt"))
            }
            until("confirmed by Command"); shot("tracking-sos-ack")
        } finally {
            controller.pause().stop().destroy()
            app.finishForTests()
        }
    }
}
