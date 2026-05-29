<!DOCTYPE html>
<html lang="${(locale.currentLanguageTag)!'ru'}">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1, shrink-to-fit=no">
    <title>GrabIt — Код подтверждения</title>
    <link rel="stylesheet" href="${url.resourcesPath}/css/grabit.css">
</head>
<body>
<div class="page-wrap">

    <div class="brand">
        <span class="brand-name">GrabIt</span>
    </div>

    <div class="card">
        <div class="card-title">Код подтверждения</div>

        <#if message?has_content>
            <div class="alert alert-${message.type}">${message.summary}</div>
        </#if>

        <p class="hint">
            Введите одноразовый код из вашего приложения-аутентификатора.
        </p>

        <form id="kc-otp-login-form" action="${url.loginAction}" method="post" class="form">

            <#if otpLogin.userConfiguredOtpCredentials?? && otpLogin.userConfiguredOtpCredentials?size gt 1>
                <div class="form-group otp-select">
                    <label class="form-label" for="selectedCredentialId">Устройство</label>
                    <select id="selectedCredentialId" name="selectedCredentialId">
                        <#list otpLogin.userConfiguredOtpCredentials as credential>
                            <option value="${credential.id}"
                                <#if credential.id == otpLogin.selectedCredentialId>selected</#if>>
                                ${(credential.userLabel!'Устройство')}
                            </option>
                        </#list>
                    </select>
                </div>
            </#if>

            <div class="form-group">
                <label class="form-label" for="otp">Код</label>
                <input id="otp" name="otp" type="text"
                       class="form-input"
                       autocomplete="one-time-code"
                       inputmode="numeric"
                       autofocus />
            </div>

            <button id="kc-login" type="submit" class="btn-primary">Подтвердить</button>
        </form>
    </div>

</div>
</body>
</html>