<!DOCTYPE html>
<html lang="${(locale.currentLanguageTag)!'ru'}">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1, shrink-to-fit=no">
    <title>GrabIt — Подтверждение email</title>
    <link rel="stylesheet" href="${url.resourcesPath}/css/grabit.css">
</head>
<body>
<div class="page-wrap">

    <div class="brand">
        <span class="brand-name">GrabIt</span>
    </div>

    <div class="card">
        <span class="status-icon">📧</span>
        <div class="status-title">Подтвердите email</div>
        <div class="status-body">
            Мы отправили письмо со ссылкой для подтверждения на
            <#if user.email??><strong>${user.email}</strong><#else>ваш адрес</#if>.
            Перейдите по ссылке в письме, чтобы продолжить.
        </div>

        <#if message?has_content && message.type == 'error'>
            <div class="alert alert-error">${message.summary}</div>
        </#if>

        <p class="hint" style="text-align:center;">
            Не пришло письмо? Проверьте папку «Спам» или
        </p>

        <a href="${url.loginAction}" class="btn-secondary">Отправить письмо повторно</a>
    </div>

</div>
</body>
</html>