package drive.host;

import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import java.nio.ByteBuffer;
import java.security.KeyStore;
import java.security.GeneralSecurityException;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

/** Host-only Android Keystore adapter. Call install before mobile.Start. */
public final class AndroidVault {
    private static final String STORE = "AndroidKeyStore";
    private static final String CIPHER = "AES/GCM/NoPadding";
    private static final int NONCE = 12;
    private final SecretKey key;
    private static native boolean bind(AndroidVault provider);

    public static synchronized boolean install(boolean debug) {
        AndroidVault provider = create(debug ? "profile-dev" : "profile");
        if (provider == null) return false;
        try {
            System.loadLibrary("drive");
            return bind(provider);
        } catch (LinkageError | RuntimeException unavailable) {
            return false;
        }
    }

    private AndroidVault(SecretKey key) {
        this.key = key;
    }

    // A stable, non-secret profile ID is provided by the host. If Keystore
    // is unavailable, leave the Go runtime in memory-only mode.
    static synchronized AndroidVault create(String profileId) {
        if (profileId == null || !profileId.matches("[A-Za-z0-9_-]{1,128}")) {
            return null;
        }
        String alias = "OpenListDrive.session." + profileId;
        try {
            KeyStore store = KeyStore.getInstance(STORE);
            store.load(null);
            SecretKey key = (SecretKey) store.getKey(alias, null);
            if (key == null) {
                KeyGenerator generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, STORE);
                generator.init(new KeyGenParameterSpec.Builder(alias,
                        KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                        .setKeySize(256)
                        .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                        .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                        .setRandomizedEncryptionRequired(true)
                        .build());
                key = generator.generateKey();
            }
            return new AndroidVault(key);
        } catch (GeneralSecurityException | java.io.IOException | RuntimeException unavailable) {
            return null;
        }
    }

    public byte[] seal(byte[] scope, byte[] clear) throws GeneralSecurityException {
        Cipher cipher = Cipher.getInstance(CIPHER);
        cipher.init(Cipher.ENCRYPT_MODE, key);
        cipher.updateAAD(scope);
        byte[] iv = cipher.getIV();
        if (iv.length != NONCE) throw new GeneralSecurityException("Unexpected IV length");
        byte[] data = cipher.doFinal(clear);
        return ByteBuffer.allocate(NONCE + data.length).put(iv).put(data).array();
    }

    public byte[] open(byte[] scope, byte[] sealed) throws GeneralSecurityException {
        if (sealed == null || sealed.length < NONCE + 16) {
            throw new GeneralSecurityException("Truncated session");
        }
        Cipher cipher = Cipher.getInstance(CIPHER);
        cipher.init(Cipher.DECRYPT_MODE, key, new GCMParameterSpec(128, sealed, 0, NONCE));
        cipher.updateAAD(scope);
        return cipher.doFinal(sealed, NONCE, sealed.length - NONCE);
    }
}
