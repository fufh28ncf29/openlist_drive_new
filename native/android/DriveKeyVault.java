package drive.host;

import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import keyvault.Keyvault;
import keyvault.Provider;

/** Adapter for gomobile hosts. Tauri binds the same AndroidVault through JNI. */
public final class DriveKeyVault implements Provider {
    private final AndroidVault vault;

    private DriveKeyVault(AndroidVault vault) {
        this.vault = vault;
    }

    public static synchronized boolean install(String profileId) {
        AndroidVault vault = AndroidVault.create(profileId);
        if (vault == null) return false;
        Keyvault.install(new DriveKeyVault(vault));
        return true;
    }

    @Override
    public byte[] seal(String scope, byte[] clear) throws GeneralSecurityException {
        return vault.seal(scope.getBytes(StandardCharsets.UTF_8), clear);
    }

    @Override
    public byte[] open(String scope, byte[] sealed) throws GeneralSecurityException {
        return vault.open(scope.getBytes(StandardCharsets.UTF_8), sealed);
    }
}
