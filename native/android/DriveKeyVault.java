package drive.host;

import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.security.GeneralSecurityException;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;
import keyvault.Keyvault;
import keyvault.Provider;

/** Host-only Android Keystore adapter. Call install before mobile.Start. */
public final class DriveKeyVault implements Provider {
    private static final String STORE = "AndroidKeyStore";
    private static final String CIPHER = "AES/GCM/NoPadding";
    private static final int NONCE = 12;
    private final SecretKey key;

    private DriveKeyVault(SecretKey key) {
        this.key = key;
    }

    // A stable, non-secret profile ID is provided by the host. If Keystore
    // is unavailable, leave the Go runtime in memory-only mode.
    public static synchronized boolean install(String profileId) {
        if (profileId == null || !profileId.matches("[A-Za-z0-9_-]{1,128}")) {
            return false;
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
            Keyvault.install(new DriveKeyVault(key));
            return true;
        } catch (GeneralSecurityException | java.io.IOException | RuntimeException unavailable) {
            return false;
        }
    }

    @Override
    public byte[] seal(String scope, byte[] clear) throws GeneralSecurityException {
        Cipher cipher = Cipher.getInstance(CIPHER);
        cipher.init(Cipher.ENCRYPT_MODE, key);
        cipher.updateAAD(scope.getBytes(StandardCharsets.UTF_8));
        byte[] iv = cipher.getIV();
        if (iv.length != NONCE) throw new GeneralSecurityException("Unexpected IV length");
        byte[] data = cipher.doFinal(clear);
        return ByteBuffer.allocate(NONCE + data.length).put(iv).put(data).array();
    }

    @Override
    public byte[] open(String scope, byte[] sealed) throws GeneralSecurityException {
        if (sealed == null || sealed.length < NONCE + 16) {
            throw new GeneralSecurityException("Truncated session");
        }
        Cipher cipher = Cipher.getInstance(CIPHER);
        cipher.init(Cipher.DECRYPT_MODE, key, new GCMParameterSpec(128, sealed, 0, NONCE));
        cipher.updateAAD(scope.getBytes(StandardCharsets.UTF_8));
        return cipher.doFinal(sealed, NONCE, sealed.length - NONCE);
    }
}
