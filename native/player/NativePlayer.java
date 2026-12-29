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
import androidx.media3.exoplayer.ExoPlayer;
import androidx.media3.ui.PlayerView;
import java.lang.ref.WeakReference;

@android.annotation.SuppressLint("UnsafeOptInUsageError")
public final class NativePlayer {
    private static volatile WeakReference<Activity> host = new WeakReference<>(null);
    private static native void bind();

    public static void install(Activity activity) {
        host = new WeakReference<>(activity);
        System.loadLibrary("drive");
        bind();
    }

    public static boolean launch(String uri, long start) {
        Activity a = host.get();
        if (a == null || a.isFinishing() || a.isDestroyed()) return false;
        a.runOnUiThread(() -> {
            if (a.isFinishing() || a.isDestroyed()) return;
            Dialog dialog = new Dialog(a, android.R.style.Theme_Material_NoActionBar_Fullscreen);
            FrameLayout frame = new FrameLayout(a);
            PlayerView view = new PlayerView(a);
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
            ExoPlayer player = new ExoPlayer.Builder(a).build();
            view.setPlayer(player);
            dialog.setOnDismissListener(d -> {
                view.setPlayer(null);
                player.release();
            });
            player.addListener(new Player.Listener() {
                @Override public void onPlayerError(PlaybackException error) {
                    Toast.makeText(a, "无法播放，请重试或返回预览", Toast.LENGTH_LONG).show();
                    dialog.dismiss();
                }
            });
            dialog.show();
            player.setMediaItem(MediaItem.fromUri(uri), start);
            player.prepare();
            player.play();
        });
        return true;
    }
}
