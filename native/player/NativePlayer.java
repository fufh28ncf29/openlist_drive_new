package drive.host;

import android.app.Activity;
import android.app.Dialog;
import android.view.Gravity;
import android.view.View;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.Toast;
import androidx.media3.common.MediaItem;
import androidx.media3.common.PlaybackException;
import androidx.media3.common.Player;
import androidx.media3.exoplayer.DefaultRenderersFactory;
import androidx.media3.exoplayer.ExoPlayer;
import androidx.media3.ui.PlayerView;
import java.lang.ref.WeakReference;

@android.annotation.SuppressLint("UnsafeOptInUsageError")
public final class NativePlayer {
    private static volatile WeakReference<Activity> host = new WeakReference<>(null);
    private static native void bind();

    private static native void progress(String uri, long position, long duration, int end);

    public static void install(Activity activity) {
        host = new WeakReference<>(activity);
        System.loadLibrary("drive");
        bind();
    }

    public static boolean launch(String uri, long start) {
        Activity a = host.get();
        if (a == null || a.isFinishing() || a.isDestroyed()) return false;
        a.runOnUiThread(() -> {
            if (a.isFinishing() || a.isDestroyed()) { progress(uri, -1, 0, 3); return; }
            Dialog dialog = new Dialog(a, android.R.style.Theme_Material_NoActionBar_Fullscreen);
            FrameLayout frame = new FrameLayout(a);
            PlayerView view = new PlayerView(a);
            view.setShowSubtitleButton(true);
            view.setControllerShowTimeoutMs(4000);
            frame.addView(view, new FrameLayout.LayoutParams(-1, -1));
            Button close = new Button(a);
            close.setText("关闭");
            close.setOnClickListener(v -> dialog.dismiss());
            frame.addView(close, new FrameLayout.LayoutParams(-2, -2, Gravity.TOP | Gravity.END));
            dialog.setContentView(frame);
            dialog.getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
            dialog.getWindow().getDecorView().setSystemUiVisibility(
                View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION |
                View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY | View.SYSTEM_UI_FLAG_LAYOUT_STABLE);
            androidx.media3.common.AudioAttributes audio = new androidx.media3.common.AudioAttributes.Builder()
                .setUsage(androidx.media3.common.C.USAGE_MEDIA)
                .setContentType(androidx.media3.common.C.AUDIO_CONTENT_TYPE_MOVIE)
                .build();
            DefaultRenderersFactory renderers = new DefaultRenderersFactory(a)
                .setExtensionRendererMode(DefaultRenderersFactory.EXTENSION_RENDERER_MODE_ON)
                .setEnableDecoderFallback(true);
            ExoPlayer player = new ExoPlayer.Builder(a, renderers)
                .setAudioAttributes(audio, true)
                .setHandleAudioBecomingNoisy(true)
                .build();
            view.setPlayer(player);
            Runnable sample = new Runnable() {
                @Override public void run() {
                    if (!dialog.isShowing()) return;
                    if (player.isPlaying()) progress(uri, player.getCurrentPosition(), player.getDuration(), 0);
                    view.postDelayed(this, 1500);
                }
            };
            dialog.setOnDismissListener(d -> {
                view.removeCallbacks(sample);
                progress(uri, player.getCurrentPosition(), player.getDuration(),
                    player.getPlayerError() != null ? 3 : player.getPlaybackState() == Player.STATE_ENDED ? 2 : 1);
                view.setPlayer(null);
                player.release();
            });
            player.addListener(new Player.Listener() {
                @Override public void onPlaybackStateChanged(int state) {
                    if (state == Player.STATE_ENDED) dialog.dismiss();
                }
                @Override public void onIsPlayingChanged(boolean playing) {
                    if (!playing && player.getPlaybackState() == Player.STATE_READY)
                        progress(uri, player.getCurrentPosition(), player.getDuration(), 0);
                }
                @Override public void onPlayerError(PlaybackException error) {
                    Toast.makeText(a, "无法播放，请重试或返回预览", Toast.LENGTH_LONG).show();
                    dialog.dismiss();
                }
            });
            dialog.show();
            view.postDelayed(sample, 1500);
            if (android.os.Build.VERSION.SDK_INT >= 30) {
                android.view.WindowInsetsController bars = dialog.getWindow().getInsetsController();
                if (bars != null) {
                    bars.setSystemBarsBehavior(android.view.WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
                    bars.hide(android.view.WindowInsets.Type.systemBars());
                }
            }
            player.setMediaItem(MediaItem.fromUri(uri), start);
            player.prepare();
            player.play();
        });
        return true;
    }
}
